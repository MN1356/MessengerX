package client

import "sort"

// The browsing cursor is independent of the bounded realtime cache. A page is
// returned explicitly even when its older items are immediately evicted.
type historyPage struct {
	before   int64
	beforeID string
	items    map[string]Message
	next     msgRange
	hasMore  bool
	detached bool
}

func (p *historyPage) older(ts int64, id string) bool {
	return ts > 0 && (p.before <= 0 || ts < p.before || (ts == p.before && id < p.beforeID))
}

func (p *historyPage) applyRange(ts int64, id string, more bool) {
	if p.older(ts, id) && (p.next.MinTimestampMs == 0 || ts < p.next.MinTimestampMs || (ts == p.next.MinTimestampMs && id < p.next.MinMessageID)) {
		p.next = msgRange{MinTimestampMs: ts, MinMessageID: id, HasMoreBefore: more}
		p.hasMore = more
	}
}

func (p *historyPage) add(msg *Message) {
	if p.older(msg.TimestampMs, msg.ID) {
		p.items[msg.ID] = cloneMessage(msg)
		p.applyRange(msg.TimestampMs, msg.ID, p.hasMore)
	}
}

// Caller holds m.mu.
func (m *Manager) historyResultLocked(tid int64, page []*Message) []Message {
	byID := make(map[string]Message, len(page)+len(m.messages[tid]))
	for _, msg := range page {
		if msg != nil {
			byID[msg.ID] = cloneMessage(msg)
		}
	}
	for _, msg := range m.messages[tid] {
		byID[msg.ID] = cloneMessage(msg)
	}
	out := make([]Message, 0, len(byID))
	for _, msg := range byID {
		if nick := m.threadNicknames[tid][msg.SenderID]; nick != "" {
			msg.SenderNickname = nick
		}
		out = append(out, msg)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].TimestampMs != out[j].TimestampMs {
			return out[i].TimestampMs < out[j].TimestampMs
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (m *Manager) finishHistoryPageLocked(tid int64, page *historyPage) ([]Message, bool) {
	items := make([]*Message, 0, len(page.items))
	for _, msg := range page.items {
		cp := msg
		items = append(items, &cp)
	}
	more := page.hasMore && page.next.MinTimestampMs > 0
	if !page.detached {
		if m.historyBrowse == nil {
			m.historyBrowse = make(map[int64]msgRange)
		}
		cursor := page.next
		if cursor.MinTimestampMs == 0 {
			cursor.MinTimestampMs, cursor.MinMessageID = page.before, page.beforeID
		}
		cursor.HasMoreBefore = more
		m.historyBrowse[tid] = cursor
		// Only mark the retained cache complete if the terminal page reached
		// its edge. A reopened chat must be able to refetch evicted pages.
		if !more {
			r := m.ranges[tid]
			if r != nil && cursor.MinTimestampMs == r.MinTimestampMs && cursor.MinMessageID == r.MinMessageID {
				r.HasMoreBefore = false
			} else if r == nil {
				cached := m.messages[tid]
				if len(cached) == 0 || (cached[0].TimestampMs == cursor.MinTimestampMs && cached[0].ID == cursor.MinMessageID) {
					m.ranges[tid] = &cursor
				}
			}
		}
	}
	return m.historyResultLocked(tid, items), more
}
