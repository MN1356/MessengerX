package client

import "go.mau.fi/mautrix-meta/pkg/messagix/table"

type lightspeedDeliveryInfo struct {
	push           bool
	catchup        bool
	liveResync     bool
	olderRanges    []*table.LSInsertNewMessageRange
	previousTail   int64
	evictedThrough int64
	readThrough    int64
}

func isLightspeedGroup(threadType int64) bool {
	switch table.ThreadType(threadType) {
	case table.GROUP_THREAD, table.ROOM, table.COMMUNITY_GROUP,
		table.COMMUNITY_PRIVATE_HIDDEN_JOINED_THREAD, table.COMMUNITY_SUB_THREAD:
		return true
	}
	return false
}

// Compare each row with the cache as it was before any message in this frame
// was inserted. Upsert rows in a push do not necessarily arrive in time order.
func (m *Manager) lightspeedDeliveryInfoLocked(tbl *table.LSTable, collect bool) map[int64]lightspeedDeliveryInfo {
	if !collect {
		return nil
	}
	info := make(map[int64]lightspeedDeliveryInfo)
	recordCache := func(threadID int64) {
		tid := m.mapThreadKeyLocked(threadID)
		if _, ok := info[tid]; ok {
			return
		}
		state := lightspeedDeliveryInfo{}
		if thread := m.threads[tid]; thread != nil {
			state.readThrough = thread.SelfReadWatermarkMs
			state.evictedThrough = thread.EvictedMessageThroughMs
		}
		if items := m.messages[tid]; len(items) > 0 {
			state.previousTail = items[len(items)-1].TimestampMs
		}
		info[tid] = state
	}
	for _, msg := range tbl.LSUpsertMessage {
		if msg != nil {
			recordCache(msg.ThreadKey)
		}
	}
	for _, msg := range tbl.LSInsertMessage {
		if msg != nil {
			recordCache(msg.ThreadKey)
		}
	}
	for _, msg := range tbl.LSDeleteThenInsertMessage {
		if msg != nil {
			recordCache(msg.ThreadKey)
		}
	}
	for _, span := range tbl.LSInsertNewMessageRange {
		if span.HasMoreAfter {
			tid := m.mapThreadKeyLocked(span.ThreadKey)
			state := info[tid]
			state.olderRanges = append(state.olderRanges, span)
			info[tid] = state
		}
	}
	return info
}

func (info lightspeedDeliveryInfo) isOlderRange(msg *Message) bool {
	for _, span := range info.olderRanges {
		if (span.MinMessageId != "" && msg.ID == span.MinMessageId) ||
			(span.MaxMessageId != "" && msg.ID == span.MaxMessageId) {
			return true
		}
		// A range can omit timestamps. Keep unknown historical ranges silent.
		if (span.MinTimestampMs <= 0 || msg.TimestampMs >= span.MinTimestampMs) &&
			(span.MaxTimestampMs <= 0 || msg.TimestampMs <= span.MaxTimestampMs) {
			return true
		}
	}
	return false
}

// Store only our own read watermark, independently of receipts from peers.
func (m *Manager) applyLightspeedSelfReadsLocked(tbl *table.LSTable) {
	markRead := func(threadID, watermark int64) {
		if thread := m.threads[m.mapThreadKeyLocked(threadID)]; thread != nil {
			thread.SelfReadWatermarkMs = max(thread.SelfReadWatermarkMs, watermark)
		}
	}
	for _, read := range tbl.LSMarkThreadRead {
		markRead(read.ThreadKey, read.LastReadWatermarkTimestampMs)
	}
	for _, read := range tbl.LSMarkThreadReadV2 {
		markRead(read.ThreadKey, read.LastReadWatermarkTimestampMs)
	}
	for _, read := range tbl.LSUpdateReadReceipt {
		if read.ContactId == m.userID {
			markRead(read.ThreadKey, read.ReadWatermarkTimestampMs)
		}
	}
	for _, thread := range tbl.LSDeleteThenInsertThread {
		markRead(thread.ThreadKey, thread.LastReadWatermarkTimestampMs)
	}
	for _, thread := range tbl.LSUpdateOrInsertThread {
		markRead(thread.ThreadKey, thread.LastReadWatermarkTimestampMs)
	}
}
