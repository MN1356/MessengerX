package client

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"go.mau.fi/mautrix-meta/pkg/messagix/socket"
	"go.mau.fi/mautrix-meta/pkg/messagix/table"
)

type pollState struct {
	PollID       int64
	ThreadID     int64
	RawThreadKey int64
	MessageID    string
	Question     string
	Options      []table.PollOption
	Votes        map[int64][]int64
	Complete     bool
}

func isPollAdminText(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	if lower == "" || strings.HasPrefix(lower, "[poll]") {
		return false
	}
	return strings.Contains(lower, " voted for ") ||
		strings.Contains(lower, " removed their vote") ||
		strings.Contains(lower, " created a poll") ||
		strings.Contains(lower, " added an option") ||
		strings.Contains(lower, " bình chọn") ||
		strings.Contains(lower, " bỏ phiếu") ||
		strings.Contains(lower, " tạo cuộc thăm dò")
}

func countPollOptionVotes(votes map[int64][]int64, selfID int64) (map[int64]int, map[int64]bool) {
	counts := make(map[int64]int)
	selfSelected := make(map[int64]bool)
	for actor, selected := range votes {
		for _, optID := range selected {
			counts[optID]++
			if selfID != 0 && actor == selfID {
				selfSelected[optID] = true
			}
		}
	}
	return counts, selfSelected
}

func buildPollOptionViews(options []table.PollOption, votes map[int64][]int64, selfID int64) []PollOptionView {
	if len(options) == 0 {
		return nil
	}
	counts, selfSelected := countPollOptionVotes(votes, selfID)
	out := make([]PollOptionView, 0, len(options))
	for _, opt := range options {
		optText := strings.TrimSpace(opt.Text)
		if optText == "" {
			continue
		}
		out = append(out, PollOptionView{
			ID:       opt.OptionID,
			Text:     optText,
			Votes:    counts[opt.OptionID],
			Selected: selfSelected[opt.OptionID],
		})
	}
	return out
}

func formatPollText(question string, options []table.PollOption, votes map[int64][]int64, selfID int64) string {
	question = strings.TrimSpace(question)
	counts, selfSelected := countPollOptionVotes(votes, selfID)

	var b strings.Builder
	if question != "" {
		b.WriteString("[Poll] ")
		b.WriteString(question)
	} else {
		b.WriteString("[Poll]")
	}
	for _, opt := range options {
		optText := strings.TrimSpace(opt.Text)
		if optText == "" {
			continue
		}
		if selfSelected[opt.OptionID] {
			b.WriteString("\n✓ ")
		} else {
			b.WriteString("\n• ")
		}
		b.WriteString(optText)
		if c := counts[opt.OptionID]; c > 0 {
			fmt.Fprintf(&b, " (%d)", c)
		}
	}
	return b.String()
}

func (m *Manager) getOrCreatePollLocked(pollID, threadID, rawThreadKey int64) *pollState {
	if m.polls == nil {
		m.polls = make(map[int64]*pollState)
	}
	ps, ok := m.polls[pollID]
	if !ok {
		ps = &pollState{
			PollID:       pollID,
			ThreadID:     threadID,
			RawThreadKey: rawThreadKey,
			Votes:        make(map[int64][]int64),
		}
		m.polls[pollID] = ps
	} else {
		if ps.ThreadID == 0 && threadID != 0 {
			ps.ThreadID = threadID
		}
		if ps.RawThreadKey == 0 && rawThreadKey != 0 {
			ps.RawThreadKey = rawThreadKey
		}
		if ps.Votes == nil {
			ps.Votes = make(map[int64][]int64)
		}
	}
	return ps
}

func (m *Manager) updatePollAnchorMessageLocked(ps *pollState, publish bool) {
	if ps == nil || ps.MessageID == "" {
		return
	}
	formatted := formatPollText(ps.Question, ps.Options, ps.Votes, m.userID)
	optViews := buildPollOptionViews(ps.Options, ps.Votes, m.userID)
	for _, msg := range m.messages[ps.ThreadID] {
		if msg == nil || msg.ID != ps.MessageID {
			continue
		}
		if msg.Text != formatted || msg.Kind != "poll" || msg.PollID != ps.PollID || msg.PollQuestion != ps.Question || !slices.Equal(msg.PollOptions, optViews) {
			msg.Kind = "poll"
			msg.PollID = ps.PollID
			msg.PollQuestion = ps.Question
			msg.PollOptions = optViews
			msg.Text = formatted
			m.refreshThreadSnippetFromMsgLocked(msg, publish)
			if publish {
				cp := cloneMessage(msg)
				m.pushEventLocked(Event{Type: "message", ThreadID: ps.ThreadID, Message: &cp})
			}
		}
		return
	}
}

func (m *Manager) demoteDuplicatePollMessagesLocked(threadID, pollID int64, keepMsgID string, publish bool) {
	if threadID <= 0 || pollID == 0 || keepMsgID == "" {
		return
	}
	for _, msg := range m.messages[threadID] {
		if msg == nil || msg.Kind != "poll" || msg.PollID != pollID || msg.ID == keepMsgID {
			continue
		}
		msg.Kind = "system"
		msg.PollID = 0
		msg.PollQuestion = ""
		msg.PollOptions = nil
		if strings.TrimSpace(msg.Text) == "" || strings.HasPrefix(msg.Text, "[Poll]") {
			msg.Text = "[Poll updated]"
		}
		if publish {
			cp := cloneMessage(msg)
			m.pushEventLocked(Event{Type: "message", ThreadID: threadID, Message: &cp})
		}
	}
}

func (m *Manager) markPollFetchNeededLocked(pollID int64, complete bool) bool {
	if pollID == 0 || complete || !m.connected || m.cli == nil {
		return false
	}
	if m.pollFetchTried == nil {
		m.pollFetchTried = make(map[int64]bool)
	}
	if m.pollFetchTried[pollID] {
		return false
	}
	m.pollFetchTried[pollID] = true
	return true
}

func (m *Manager) ingestPollWrappedMessageLocked(threadID int64, wm *table.WrappedMessage, isInitial bool) (string, bool, bool) {
	if wm == nil || wm.PollID == 0 {
		return "", false, false
	}
	ps := m.getOrCreatePollLocked(wm.PollID, threadID, wm.ThreadKey)
	if q := strings.TrimSpace(wm.PollQuestion); q != "" {
		ps.Question = q
	} else if ps.Question == "" && wm.PollEventType == table.PollEventCreate {
		if t := strings.TrimSpace(wm.Text); t != "" {
			ps.Question = t
		}
	}

	for _, opt := range wm.PollOptions {
		optText := strings.TrimSpace(opt.Text)
		if opt.OptionID == 0 && optText == "" {
			continue
		}
		updated := false
		for i := range ps.Options {
			if ps.Options[i].OptionID == opt.OptionID && opt.OptionID != 0 {
				if optText != "" && ps.Options[i].Text != optText {
					ps.Options[i].Text = optText
				}
				updated = true
				break
			}
		}
		if !updated {
			ps.Options = append(ps.Options, table.PollOption{
				OptionID: opt.OptionID,
				Text:     optText,
			})
		}
	}

	for _, v := range wm.PollVotes {
		if v == nil || v.ContactID == 0 || v.OptionID == 0 {
			continue
		}
		cur := ps.Votes[v.ContactID]
		if !slices.Contains(cur, v.OptionID) {
			ps.Votes[v.ContactID] = append(cur, v.OptionID)
		}
	}
	for _, r := range wm.PollRemovals {
		if r == nil || r.ContactID == 0 || r.OptionID == 0 {
			continue
		}
		cur := ps.Votes[r.ContactID]
		if len(cur) == 0 {
			continue
		}
		filtered := slices.DeleteFunc(cur, func(id int64) bool { return id == r.OptionID })
		if len(filtered) == 0 {
			delete(ps.Votes, r.ContactID)
		} else {
			ps.Votes[r.ContactID] = filtered
		}
	}

	if wm.PollOptionsComplete {
		ps.Complete = true
	}

	var outText string
	var isAnchor bool
	if ps.MessageID == "" || wm.PollEventType == table.PollEventCreate || ps.MessageID == wm.MessageId {
		if ps.MessageID != "" && wm.PollEventType == table.PollEventCreate && ps.MessageID != wm.MessageId {
			m.demoteDuplicatePollMessagesLocked(threadID, wm.PollID, wm.MessageId, !isInitial)
		}
		ps.MessageID = wm.MessageId
		isAnchor = true
		outText = formatPollText(ps.Question, ps.Options, ps.Votes, m.userID)
	} else {
		m.updatePollAnchorMessageLocked(ps, !isInitial)
		if t := strings.TrimSpace(wm.Text); t != "" {
			outText = t
		} else if len(wm.PollOptions) > 0 {
			var added []string
			for _, o := range wm.PollOptions {
				if s := strings.TrimSpace(o.Text); s != "" {
					added = append(added, s)
				}
			}
			if len(added) > 0 {
				outText = "[Poll] Added option: " + strings.Join(added, ", ")
			} else {
				outText = "[Poll] Added option"
			}
		} else {
			outText = "[Poll] Voted"
		}
	}

	needFetch := m.markPollFetchNeededLocked(wm.PollID, ps.Complete)
	return outText, isAnchor, needFetch
}

func (m *Manager) applyPollSnapshotLocked(data *table.PollData, publish bool) {
	if data == nil || m.polls == nil {
		return
	}
	ps := m.polls[data.PollID]
	if ps == nil {
		return
	}
	if len(data.Options) > 0 {
		ps.Options = slices.Clone(data.Options)
	}
	if data.Votes != nil {
		cloned := make(map[int64][]int64, len(data.Votes))
		for k, v := range data.Votes {
			cloned[k] = slices.Clone(v)
		}
		ps.Votes = cloned
	}
	ps.Complete = true
	m.updatePollAnchorMessageLocked(ps, publish)
}

func (m *Manager) applyAdminPollCTALocked(cta *table.LSApplyAdminMessageCTAV2, isInitial bool) {
	if cta == nil || (cta.PollID == 0 && cta.Type != "admin_msg_poll_details") {
		return
	}
	threadID := m.mapThreadKeyLocked(cta.ThreadKey)
	if threadID <= 0 {
		return
	}

	var formatted string
	var pollQuestion string
	var optViews []PollOptionView
	var needFetch bool
	if cta.PollID != 0 {
		ps := m.getOrCreatePollLocked(cta.PollID, threadID, cta.ThreadKey)
		if ps.Question == "" && strings.TrimSpace(cta.Question) != "" {
			ps.Question = strings.TrimSpace(cta.Question)
		}
		if ps.MessageID == "" && cta.MessageID != "" {
			ps.MessageID = cta.MessageID
		} else if ps.MessageID != "" && cta.MessageID != "" && cta.MessageID != ps.MessageID {
			m.updatePollAnchorMessageLocked(ps, !isInitial)
			if m.markPollFetchNeededLocked(cta.PollID, ps.Complete) {
				go m.fetchPollDetails(cta.ThreadKey, threadID, cta.PollID)
			}
			return
		}
		pollQuestion = ps.Question
		formatted = formatPollText(ps.Question, ps.Options, ps.Votes, m.userID)
		optViews = buildPollOptionViews(ps.Options, ps.Votes, m.userID)
		needFetch = m.markPollFetchNeededLocked(cta.PollID, ps.Complete)
	} else {
		pollQuestion = strings.TrimSpace(cta.Question)
		formatted = formatPollText(cta.Question, nil, nil, m.userID)
	}

	if cta.MessageID != "" {
		found := false
		for _, msg := range m.messages[threadID] {
			if msg == nil || msg.ID != cta.MessageID {
				continue
			}
			found = true
			if cta.PollID != 0 && (strings.TrimSpace(msg.Text) == "" || strings.HasPrefix(msg.Text, "[Poll]") || isMediaPlaceholder(msg.Text)) {
				changed := msg.Text != formatted || msg.Kind != "poll" || msg.PollID != cta.PollID || msg.PollQuestion != pollQuestion || !slices.Equal(msg.PollOptions, optViews)
				if changed {
					msg.Text = formatted
					msg.Kind = "poll"
					msg.PollID = cta.PollID
					msg.PollQuestion = pollQuestion
					msg.PollOptions = optViews
					m.refreshThreadSnippetFromMsgLocked(msg, !isInitial)
					if !isInitial {
						cp := cloneMessage(msg)
						m.pushEventLocked(Event{Type: "message", ThreadID: threadID, Message: &cp})
					}
				}
			}
			break
		}
		if !found && cta.TimestampMS > 0 && strings.TrimSpace(cta.Question) != "" {
			msgKind := "poll"
			if cta.PollID == 0 {
				msgKind = "system"
			}
			m.upsertMessageLocked(&Message{
				ID:           cta.MessageID,
				ThreadID:     threadID,
				Text:         formatted,
				Kind:         msgKind,
				PollID:       cta.PollID,
				PollQuestion: pollQuestion,
				PollOptions:  optViews,
				TimestampMs:  cta.TimestampMS,
			}, !isInitial)
			m.signalHistoryWaitersLocked(threadID)
		}
	}

	if needFetch {
		go m.fetchPollDetails(cta.ThreadKey, threadID, cta.PollID)
	}
}

func (m *Manager) fetchPollDetails(rawThreadKey, threadID, pollID int64) {
	if pollID == 0 {
		return
	}
	if rawThreadKey == 0 {
		rawThreadKey = threadID
	}
	m.mu.RLock()
	cli := m.cli
	connected := m.connected
	m.mu.RUnlock()
	if !connected || cli == nil {
		m.mu.Lock()
		delete(m.pollFetchTried, pollID)
		m.mu.Unlock()
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	resp, err := cli.ExecuteTasks(ctx, &socket.PollPointQueryTask{
		ThreadKey: rawThreadKey,
		PollID:    pollID,
		SyncGroup: 1,
	})
	cancel()
	if err != nil {
		m.logger.Warn().Err(err).Int64("thread_id", threadID).Int64("poll_id", pollID).Msg("PollPointQueryTask failed")
		m.mu.Lock()
		delete(m.pollFetchTried, pollID)
		m.mu.Unlock()
		return
	}
	if resp != nil {
		m.logger.Info().
			Int64("thread_id", threadID).
			Int64("poll_id", pollID).
			Int("placeholders", len(resp.LSHandlePlaceholderPollData)).
			Int("options", len(resp.LSAddPollOption)).
			Int("votes", len(resp.LSAddPollVote)).
			Msg("PollPointQueryTask completed")
		m.mu.Lock()
		m.ingestTableLocked(resp, false)
		m.mu.Unlock()
		m.schedulePersistCacheSnapshot()
	}
}

func (m *Manager) fetchPendingPolls() {
	m.mu.Lock()
	if !m.connected || m.cli == nil || len(m.polls) == 0 {
		m.mu.Unlock()
		return
	}
	var targets []*pollState
	for _, ps := range m.polls {
		if ps == nil || ps.PollID == 0 || ps.Complete {
			continue
		}
		if m.markPollFetchNeededLocked(ps.PollID, ps.Complete) {
			targets = append(targets, &pollState{
				PollID:       ps.PollID,
				ThreadID:     ps.ThreadID,
				RawThreadKey: ps.RawThreadKey,
			})
		}
	}
	m.mu.Unlock()
	for _, target := range targets {
		m.fetchPollDetails(target.RawThreadKey, target.ThreadID, target.PollID)
	}
}

// VotePoll submits a poll vote selection (and optional newly added options) for pollID on threadID.
func (m *Manager) VotePoll(ctx context.Context, threadID, pollID int64, selectedOptionIDs []int64, addedOptions ...string) error {
	if threadID <= 0 || pollID <= 0 {
		return ErrBadInput
	}

	selected := slices.Clone(selectedOptionIDs)
	slices.Sort(selected)
	selected = slices.Compact(selected)

	m.mu.Lock()
	if !m.loggedIn || !m.connected || m.cli == nil {
		m.mu.Unlock()
		return ErrNotConnected
	}
	var ps *pollState
	if m.polls != nil {
		ps = m.polls[pollID]
	}
	if ps == nil {
		for _, msg := range m.messages[threadID] {
			if msg != nil && msg.PollID == pollID {
				ps = m.getOrCreatePollLocked(pollID, threadID, threadID)
				ps.MessageID = msg.ID
				ps.Question = msg.PollQuestion
				ps.Options = make([]table.PollOption, 0, len(msg.PollOptions))
				for _, opt := range msg.PollOptions {
					ps.Options = append(ps.Options, table.PollOption{OptionID: opt.ID, Text: opt.Text})
					if opt.Selected && m.userID != 0 {
						ps.Votes[m.userID] = append(ps.Votes[m.userID], opt.ID)
					}
				}
				ps.Complete = len(ps.Options) > 0
				break
			}
		}
	}
	if ps == nil {
		m.mu.Unlock()
		return errors.New("poll not loaded")
	}

	var prev []int64
	if m.userID != 0 {
		prev = slices.Clone(ps.Votes[m.userID])
		if len(selected) == 0 {
			delete(ps.Votes, m.userID)
		} else {
			ps.Votes[m.userID] = selected
		}
		m.updatePollAnchorMessageLocked(ps, true)
	}
	cli := m.cli
	rawThreadKey := ps.RawThreadKey
	if rawThreadKey == 0 {
		rawThreadKey = threadID
	}
	existingLower := make(map[string]bool, len(ps.Options))
	for _, opt := range ps.Options {
		existingLower[strings.ToLower(strings.TrimSpace(opt.Text))] = true
	}
	var added []map[string]int
	for _, raw := range addedOptions {
		txt := strings.TrimSpace(raw)
		if txt == "" {
			continue
		}
		low := strings.ToLower(txt)
		if existingLower[low] {
			continue
		}
		existingLower[low] = true
		added = append(added, map[string]int{txt: 1})
	}
	m.mu.Unlock()

	reqCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	resp, err := cli.ExecuteTasks(reqCtx, &socket.UpdatePollTask{
		ThreadKey:       rawThreadKey,
		PollID:          pollID,
		AddedOptions:    added,
		SelectedOptions: selected,
		SyncGroup:       1,
	})
	cancel()
	if err != nil {
		m.mu.Lock()
		if m.userID != 0 {
			if len(prev) == 0 {
				delete(ps.Votes, m.userID)
			} else {
				ps.Votes[m.userID] = prev
			}
			m.updatePollAnchorMessageLocked(ps, true)
		}
		m.mu.Unlock()
		return err
	}
	if resp != nil {
		m.mu.Lock()
		m.ingestTableLocked(resp, false)
		m.mu.Unlock()
	}
	if len(added) > 0 {
		go m.fetchPollDetails(rawThreadKey, threadID, pollID)
	}
	m.schedulePersistCacheSnapshot()
	return nil
}

// CreatePoll creates a new poll with question and options in threadID.
func (m *Manager) CreatePoll(ctx context.Context, threadID int64, question string, options []string) error {
	q := strings.TrimSpace(question)
	if threadID <= 0 || q == "" {
		return fmt.Errorf("%w: question is required", ErrBadInput)
	}
	seen := make(map[string]bool)
	var opts []string
	for _, raw := range options {
		o := strings.TrimSpace(raw)
		if o == "" || seen[o] {
			continue
		}
		seen[o] = true
		opts = append(opts, o)
	}
	if len(opts) < 2 {
		return fmt.Errorf("%w: at least 2 distinct options are required", ErrBadInput)
	}

	m.mu.RLock()
	if !m.loggedIn || !m.connected || m.cli == nil {
		m.mu.RUnlock()
		return ErrNotConnected
	}
	cli := m.cli
	m.mu.RUnlock()

	reqCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	resp, err := cli.ExecuteTasks(reqCtx, &socket.CreatePollTask{
		QuestionText: q,
		ThreadKey:    threadID,
		Options:      opts,
		SyncGroup:    1,
	})
	cancel()
	if err != nil {
		return err
	}
	if resp != nil {
		m.mu.Lock()
		m.ingestTableLocked(resp, false)
		m.mu.Unlock()
	}
	m.schedulePersistCacheSnapshot()
	return nil
}
