package api

import "context"

// FetchAncestors walks up the focal post's reply chain with TweetDetail calls
// on each parent, for responses where X omitted the ancestors (a reply URL
// fetched on its own often comes back without the chain it answers). It
// returns the chain root-first with negative depths, matching the Convention
// of ConversationPage.Ancestors. A failure partway through keeps the nodes
// already found rather than discarding context.
func (c *WebClient) FetchAncestors(ctx context.Context, focal TimelinePost, maxDepth int) []ConversationPost {
	if maxDepth <= 0 {
		maxDepth = 3
	}
	var chain []ConversationPost
	seen := map[string]bool{focal.ID: true}
	parentID := focal.InReplyToID
	for depth := 0; depth < maxDepth && parentID != "" && !seen[parentID]; depth++ {
		seen[parentID] = true
		page, err := c.FetchTweetDetail(ctx, parentID, "", 20)
		if err != nil || page == nil || len(page.Posts) == 0 {
			break
		}
		parent := page.Posts[0]
		chain = append(chain, ConversationPost{TimelinePost: parent.TimelinePost})
		parentID = parent.InReplyToID
	}
	if len(chain) == 0 {
		return nil
	}
	ancestors := make([]ConversationPost, 0, len(chain))
	for j := len(chain) - 1; j >= 0; j-- {
		ancestors = append(ancestors, ConversationPost{
			TimelinePost: chain[j].TimelinePost,
			Depth:        -(j + 1),
		})
	}
	return ancestors
}
