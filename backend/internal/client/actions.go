package client

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"go.mau.fi/mautrix-meta/pkg/messagix/methods"
	"go.mau.fi/mautrix-meta/pkg/messagix/socket"
	"go.mau.fi/mautrix-meta/pkg/messagix/table"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waArmadilloApplication"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waConsumerApplication"
	"go.mau.fi/whatsmeow/proto/waMsgApplication"
	waTypes "go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

func (m *Manager) React(ctx context.Context, threadID int64, messageID, emoji string) error {
	messageID = strings.TrimSpace(messageID)
	emoji = strings.TrimSpace(emoji)
	if threadID <= 0 || messageID == "" {
		return fmt.Errorf("%w: thread_id and message_id are required", ErrBadInput)
	}

	m.mu.Lock()
	if !m.loggedIn {
		m.mu.Unlock()
		return ErrNotLoggedIn
	}
	th, ok := m.threads[threadID]
	if !ok {
		m.mu.Unlock()
		return ErrThreadNotFound
	}
	var targetMsg *Message
	for _, msg := range m.messages[threadID] {
		if msg != nil && msg.ID == messageID {
			targetMsg = msg
			break
		}
	}
	if targetMsg != nil && (targetMsg.Kind == "call" || targetMsg.Kind == "unsent") {
		m.mu.Unlock()
		return fmt.Errorf("%w: reactions are not supported for this message", ErrBadInput)
	}
	actorID := m.userID
	actorStr := strconv.FormatInt(actorID, 10)
	if actorID == 0 {
		actorStr = "self"
	}
	applied := emoji
	if targetMsg != nil && applied != "" && targetMsg.Reactions[actorStr] == applied {
		applied = ""
	}
	targetIsSelf := targetMsg != nil && targetMsg.IsSelf
	targetSenderID := int64(0)
	if targetMsg != nil {
		targetSenderID = targetMsg.SenderID
	}
	m.applyReactionLocked(threadID, messageID, actorStr, applied, true)
	isEncrypted := th.Encrypted
	threadType := th.ThreadType
	cli := m.cli
	connected := m.connected
	m.mu.Unlock()

	m.schedulePersistCacheSnapshot()

	if !connected {
		return nil
	}
	if isEncrypted {
		server := waTypes.MessengerServer
		if threadType == int64(table.ENCRYPTED_OVER_WA_GROUP) {
			server = waTypes.GroupServer
		}
		chatJID := waTypes.JID{
			User:   strconv.FormatInt(threadID, 10),
			Server: server,
		}
		key := &waCommon.MessageKey{
			RemoteJID: proto.String(chatJID.String()),
			FromMe:    proto.Bool(targetIsSelf),
			ID:        proto.String(messageID),
		}
		if server == waTypes.GroupServer && !targetIsSelf && targetSenderID > 0 {
			part := waTypes.JID{User: strconv.FormatInt(targetSenderID, 10), Server: waTypes.MessengerServer}.String()
			key.Participant = proto.String(part)
		}
		nowMs := time.Now().UnixMilli()
		waMsg := &waConsumerApplication.ConsumerApplication{
			Payload: &waConsumerApplication.ConsumerApplication_Payload{
				Payload: &waConsumerApplication.ConsumerApplication_Payload_Content{
					Content: &waConsumerApplication.ConsumerApplication_Content{
						Content: &waConsumerApplication.ConsumerApplication_Content_ReactionMessage{
							ReactionMessage: &waConsumerApplication.ConsumerApplication_ReactionMessage{
								Key:               key,
								Text:              proto.String(applied),
								SenderTimestampMS: proto.Int64(nowMs),
							},
						},
					},
				},
			},
		}
		reactID := strconv.FormatInt(methods.GenerateEpochID()&^(0x1f<<17), 10)
		if _, err := m.sendFBMessageWithRetry(ctx, chatJID, waMsg, nil, whatsmeow.SendRequestExtra{
			ID: reactID,
		}); err != nil {
			m.logger.Warn().Err(err).Int64("thread_id", threadID).Str("message_id", messageID).Msg("Send E2EE reaction failed")
			return fmt.Errorf("send E2EE reaction: %w", err)
		}
		m.logger.Info().Int64("thread_id", threadID).Str("message_id", messageID).Str("emoji", applied).Bool("e2ee", true).Msg("Sent reaction")
		return nil
	}

	if cli == nil {
		return nil
	}
	if err := cli.WaitUntilCanSendMessages(ctx, connectWaitTimeout); err != nil {
		return fmt.Errorf("%w: %v", ErrNotConnected, err)
	}
	task := &socket.SendReactionTask{
		ThreadKey:       threadID,
		TimestampMs:     time.Now().UnixMilli(),
		MessageID:       messageID,
		ActorID:         actorID,
		Reaction:        applied,
		SyncGroup:       1,
		SendAttribution: table.MESSENGER_INBOX_IN_THREAD,
	}
	if _, err := cli.ExecuteTasks(ctx, task); err != nil {
		m.logger.Warn().Err(err).Int64("thread_id", threadID).Str("message_id", messageID).Msg("Send reaction task failed")
		return fmt.Errorf("send reaction: %w", err)
	}
	m.logger.Info().Int64("thread_id", threadID).Str("message_id", messageID).Str("emoji", applied).Bool("e2ee", false).Msg("Sent reaction")
	return nil
}

// Unsend revokes/unsends a previously sent message and updates local state immediately.
func (m *Manager) Unsend(ctx context.Context, threadID int64, messageID string) error {
	messageID = strings.TrimSpace(messageID)
	if threadID <= 0 || messageID == "" {
		return fmt.Errorf("%w: thread_id and message_id are required", ErrBadInput)
	}
	m.mu.Lock()
	if !m.loggedIn {
		m.mu.Unlock()
		return ErrNotLoggedIn
	}
	th, ok := m.threads[threadID]
	if !ok {
		m.mu.Unlock()
		return ErrThreadNotFound
	}
	for _, msg := range m.messages[threadID] {
		if msg != nil && msg.ID == messageID {
			msg.Text = "Message unsent"
			msg.Kind = "unsent"
			msg.CallType = ""
			msg.CallMissed = false
			msg.FileName = ""
			msg.FileSize = 0
			msg.FileMime = ""
			msg.FilePath = ""
			msg.ImagePath = ""
			msg.LinkURL = ""
			msg.LinkTitle = ""
			msg.LinkDesc = ""
			msg.LinkImagePath = ""
			msg.ReplyToID = ""
			msg.ReplyToSender = ""
			msg.ReplyToText = ""
			msg.Reactions = nil
			cp := cloneMessage(msg)
			m.pushEventLocked(Event{Type: "message", ThreadID: threadID, Message: &cp})
			break
		}
	}
	isEncrypted := th.Encrypted
	threadType := th.ThreadType
	cli := m.cli
	connected := m.connected
	m.mu.Unlock()

	m.schedulePersistCacheSnapshot()

	if !connected {
		return nil
	}
	if isEncrypted {
		server := waTypes.MessengerServer
		if threadType == int64(table.ENCRYPTED_OVER_WA_GROUP) {
			server = waTypes.GroupServer
		}
		chatJID := waTypes.JID{
			User:   strconv.FormatInt(threadID, 10),
			Server: server,
		}
		waMsg := &waConsumerApplication.ConsumerApplication{
			Payload: &waConsumerApplication.ConsumerApplication_Payload{
				Payload: &waConsumerApplication.ConsumerApplication_Payload_ApplicationData{
					ApplicationData: &waConsumerApplication.ConsumerApplication_ApplicationData{
						ApplicationContent: &waConsumerApplication.ConsumerApplication_ApplicationData_Revoke{
							Revoke: &waConsumerApplication.ConsumerApplication_RevokeMessage{
								Key: &waCommon.MessageKey{
									RemoteJID: proto.String(chatJID.String()),
									FromMe:    proto.Bool(true),
									ID:        proto.String(messageID),
								},
							},
						},
					},
				},
			},
		}
		revokeID := strconv.FormatInt(methods.GenerateEpochID(), 10)
		if _, err := m.sendFBMessageWithRetry(ctx, chatJID, waMsg, &waMsgApplication.MessageApplication_Metadata{}, whatsmeow.SendRequestExtra{
			ID: revokeID,
		}); err != nil {
			m.logger.Warn().Err(err).Int64("thread_id", threadID).Str("message_id", messageID).Msg("Send E2EE unsend failed")
			return fmt.Errorf("unsend E2EE: %w", err)
		}
		return nil
	}
	if cli == nil {
		return nil
	}
	if _, err := cli.ExecuteTasks(ctx, &socket.DeleteMessageTask{MessageId: messageID}); err != nil {
		m.logger.Warn().Err(err).Int64("thread_id", threadID).Str("message_id", messageID).Msg("Unsend task failed")
		return fmt.Errorf("unsend: %w", err)
	}
	return nil
}

// EditMessage edits a previously sent self text message.
func (m *Manager) EditMessage(ctx context.Context, threadID int64, messageID, newText string) error {
	messageID = strings.TrimSpace(messageID)
	newText = strings.TrimSpace(newText)
	if threadID <= 0 || messageID == "" || newText == "" {
		return fmt.Errorf("%w: thread_id, message_id, and text are required", ErrBadInput)
	}
	m.mu.Lock()
	if !m.loggedIn {
		m.mu.Unlock()
		return ErrNotLoggedIn
	}
	th, ok := m.threads[threadID]
	if !ok {
		m.mu.Unlock()
		return ErrThreadNotFound
	}
	var target *Message
	for _, msg := range m.messages[threadID] {
		if msg != nil && msg.ID == messageID {
			target = msg
			break
		}
	}
	if target == nil {
		m.mu.Unlock()
		return fmt.Errorf("%w: message not found", ErrBadInput)
	}
	if !target.IsSelf || target.Kind == "unsent" {
		m.mu.Unlock()
		return fmt.Errorf("%w: only active self messages can be edited", ErrBadInput)
	}
	oldText := target.Text
	target.Text = newText
	m.refreshThreadSnippetFromMsgLocked(target, true)
	cp := cloneMessage(target)
	m.pushEventLocked(Event{Type: "message", ThreadID: threadID, Message: &cp})
	isEncrypted := th.Encrypted
	threadType := th.ThreadType
	cli := m.cli
	connected := m.connected
	m.mu.Unlock()

	if !connected {
		m.schedulePersistCacheSnapshot()
		return nil
	}

	var sendErr error
	if isEncrypted {
		server := waTypes.MessengerServer
		if threadType == int64(table.ENCRYPTED_OVER_WA_GROUP) {
			server = waTypes.GroupServer
		}
		chatJID := waTypes.JID{
			User:   strconv.FormatInt(threadID, 10),
			Server: server,
		}
		waMsg := &waConsumerApplication.ConsumerApplication{
			Payload: &waConsumerApplication.ConsumerApplication_Payload{
				Payload: &waConsumerApplication.ConsumerApplication_Payload_Content{
					Content: &waConsumerApplication.ConsumerApplication_Content{
						Content: &waConsumerApplication.ConsumerApplication_Content_EditMessage{
							EditMessage: &waConsumerApplication.ConsumerApplication_EditMessage{
								Key: &waCommon.MessageKey{
									RemoteJID: proto.String(chatJID.String()),
									FromMe:    proto.Bool(true),
									ID:        proto.String(messageID),
								},
								Message:     &waCommon.MessageText{Text: proto.String(newText)},
								TimestampMS: proto.Int64(time.Now().UnixMilli()),
							},
						},
					},
				},
			},
		}
		editID := strconv.FormatInt(methods.GenerateEpochID(), 10)
		_, sendErr = m.sendFBMessageWithRetry(ctx, chatJID, waMsg, &waMsgApplication.MessageApplication_Metadata{}, whatsmeow.SendRequestExtra{ID: editID})
	} else if cli != nil {
		_, sendErr = cli.ExecuteTasks(ctx, &socket.EditMessageTask{
			MessageID: messageID,
			Text:      newText,
		})
	}
	if sendErr != nil {
		m.mu.Lock()
		if target.Text == newText {
			target.Text = oldText
			m.refreshThreadSnippetFromMsgLocked(target, true)
			rev := cloneMessage(target)
			m.pushEventLocked(Event{Type: "message", ThreadID: threadID, Message: &rev})
		}
		m.mu.Unlock()
		return fmt.Errorf("edit message: %w", sendErr)
	}
	m.schedulePersistCacheSnapshot()
	return nil
}

// ForwardMessage forwards a message (text and/or cached media) to targetThreadID.
func (m *Manager) ForwardMessage(ctx context.Context, fromThreadID int64, messageID string, toThreadID int64) error {
	messageID = strings.TrimSpace(messageID)
	if fromThreadID <= 0 || toThreadID <= 0 || messageID == "" {
		return fmt.Errorf("%w: valid source, target, and message_id are required", ErrBadInput)
	}
	m.mu.RLock()
	if !m.loggedIn {
		m.mu.RUnlock()
		return ErrNotLoggedIn
	}
	var src *Message
	for _, msg := range m.messages[fromThreadID] {
		if msg != nil && msg.ID == messageID {
			cp := cloneMessage(msg)
			src = &cp
			break
		}
	}
	m.mu.RUnlock()
	if src == nil || src.Kind == "unsent" {
		return fmt.Errorf("%w: message cannot be forwarded", ErrBadInput)
	}
	mediaPath := src.ImagePath
	if mediaPath == "" {
		mediaPath = src.FilePath
	}
	if mediaPath != "" {
		if _, err := m.sendMediaInternal(ctx, toThreadID, mediaPath, false, 0, true, false, ""); err != nil {
			return err
		}
	}
	text := strings.TrimSpace(src.Text)
	if text == "" || isMediaPlaceholder(text) {
		if mediaPath != "" {
			return nil
		}
		text = firstNonEmpty(src.LinkURL, src.LinkTitle, src.FileName)
	}
	if text == "" {
		return fmt.Errorf("%w: nothing to forward", ErrBadInput)
	}
	_, err := m.Send(ctx, toThreadID, text, "")
	return err
}

func foldDiacriticRune(r rune) rune {
	switch r {
	case 'à', 'á', 'ả', 'ã', 'ạ', 'ă', 'ằ', 'ắ', 'ẳ', 'ẵ', 'ặ', 'â', 'ầ', 'ấ', 'ẩ', 'ẫ', 'ậ', 'ä', 'å', 'æ':
		return 'a'
	case 'đ':
		return 'd'
	case 'è', 'é', 'ẻ', 'ẽ', 'ẹ', 'ê', 'ề', 'ế', 'ể', 'ễ', 'ệ', 'ë':
		return 'e'
	case 'ì', 'í', 'ỉ', 'ĩ', 'ị', 'î', 'ï':
		return 'i'
	case 'ò', 'ó', 'ỏ', 'õ', 'ọ', 'ô', 'ồ', 'ố', 'ổ', 'ỗ', 'ộ', 'ơ', 'ờ', 'ớ', 'ở', 'ỡ', 'ợ', 'ö', 'ø':
		return 'o'
	case 'ù', 'ú', 'ủ', 'ũ', 'ụ', 'ư', 'ừ', 'ứ', 'ử', 'ữ', 'ự', 'û', 'ü':
		return 'u'
	case 'ỳ', 'ý', 'ỷ', 'ỹ', 'ỵ', 'ÿ':
		return 'y'
	case 'ñ':
		return 'n'
	case 'ç':
		return 'c'
	default:
		return r
	}
}

func foldDiacritics(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	lastSpace := true
	for _, r := range s {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		lr := foldDiacriticRune(unicode.ToLower(r))
		if unicode.IsSpace(lr) {
			if !lastSpace {
				b.WriteByte(' ')
				lastSpace = true
			}
			continue
		}
		b.WriteRune(lr)
		lastSpace = false
	}
	return strings.TrimSpace(b.String())
}

func matchesContactQuery(name, foldedQuery string, id int64) bool {
	if foldedQuery == "" {
		return true
	}
	foldedName := foldDiacritics(name)
	if strings.Contains(foldedName, foldedQuery) || strings.Contains(strconv.FormatInt(id, 10), foldedQuery) {
		return true
	}
	tokens := strings.Fields(foldedQuery)
	if len(tokens) <= 1 {
		return false
	}
	for _, tok := range tokens {
		if !strings.Contains(foldedName, tok) {
			return false
		}
	}
	return true
}

// SearchContacts searches local contacts/threads and live Messenger search when connected.
func (m *Manager) SearchContacts(ctx context.Context, query string) ([]ContactView, error) {
	trimmedQ := strings.TrimSpace(query)
	foldedQ := foldDiacritics(trimmedQ)

	m.mu.RLock()
	if !m.loggedIn {
		m.mu.RUnlock()
		return nil, ErrNotLoggedIn
	}
	cli := m.cli
	connected := m.connected
	needSync := foldedQ == "" && connected && cli != nil && !m.contactsSynced
	m.mu.RUnlock()

	if needSync {
		syncCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		resp, err := cli.ExecuteTasks(syncCtx, &socket.GetContactsTask{Limit: 200})
		cancel()
		m.mu.Lock()
		m.contactsSynced = true
		if err == nil && resp != nil {
			m.ingestTableLocked(resp, true)
			m.schedulePersistCacheSnapshot()
		}
		m.mu.Unlock()
	}

	m.mu.RLock()
	if !m.loggedIn {
		m.mu.RUnlock()
		return nil, ErrNotLoggedIn
	}
	cli = m.cli
	connected = m.connected
	userID := m.userID
	byID := make(map[int64]ContactView)
	lastActivity := make(map[int64]int64)
	addContact := func(id int64, name, avatar, subtitle string, online bool, actMs int64) {
		name = strings.TrimSpace(name)
		if id <= 0 || id == userID || name == "" {
			return
		}
		if !matchesContactQuery(name, foldedQ, id) {
			return
		}
		if actMs > lastActivity[id] {
			lastActivity[id] = actMs
		}
		cur, exists := byID[id]
		if exists {
			if cur.AvatarPath == "" && avatar != "" {
				cur.AvatarPath = avatar
			}
			if cur.Subtitle == "" && subtitle != "" {
				cur.Subtitle = subtitle
			}
			if online {
				cur.Online = true
			}
			if cur.Online || lastActivity[id] > 0 {
				cur.Section = "suggested"
			}
			byID[id] = cur
			return
		}
		sec := "contacts"
		if online || lastActivity[id] > 0 {
			sec = "suggested"
		}
		byID[id] = ContactView{
			ID:         id,
			Name:       name,
			AvatarPath: avatar,
			Subtitle:   strings.TrimSpace(subtitle),
			Online:     online,
			Section:    sec,
		}
	}
	mediaDir := m.mediaDir()
	for id, name := range m.contacts {
		av := ""
		online := m.contactOnline[id]
		var actMs int64
		if th := m.threads[id]; th != nil {
			av = th.AvatarPath
			if th.Online {
				online = true
			}
			actMs = th.LastActivityMs
		}
		if av == "" {
			for _, u := range m.contactAvatars[id] {
				if cached := findCachedMedia(mediaDir, "avatar-circ-"+u); cached != "" {
					av = cached
					break
				}
			}
		}
		addContact(id, name, av, "", online, actMs)
	}
	for _, th := range m.threads {
		if th == nil {
			continue
		}
		if th.ThreadType == 0 || table.ThreadType(th.ThreadType).IsOneToOne() {
			online := th.Online || m.contactOnline[th.ID]
			addContact(th.ID, th.Name, th.AvatarPath, "", online, th.LastActivityMs)
		}
	}
	metaAv := ""
	if th := m.threads[MetaAIMessengerID]; th != nil {
		metaAv = th.AvatarPath
	}
	addContact(MetaAIMessengerID, "Meta AI", metaAv, "AI Assistant", false, 0)
	m.mu.RUnlock()

	searchRank := make(map[int64]int64)
	if foldedQ != "" && connected && cli != nil {
		supported := []table.SearchType{
			table.SearchTypeContact, table.SearchTypeNonContact, table.SearchTypePage,
			table.SearchTypeTAMContact, table.SearchTypeAIBot,
			table.SearchTypeIGContactFollowing, table.SearchTypeIGContactNonFollowing,
			table.SearchTypeIGNonContactFollowing, table.SearchTypeIGNonContactNonFollowing,
		}
		searchCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
		var wg sync.WaitGroup
		var primaryResp, secondaryResp *table.LSTable
		var primaryErr, secondaryErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			primaryResp, primaryErr = cli.ExecuteTasks(searchCtx, &socket.SearchUserTask{
				Query:          trimmedQ,
				SupportedTypes: supported,
				SurfaceType:    5,
				Secondary:      false,
			})
		}()
		go func() {
			defer wg.Done()
			secondaryResp, secondaryErr = cli.ExecuteTasks(searchCtx, &socket.SearchUserTask{
				Query:          trimmedQ,
				SupportedTypes: supported,
				SurfaceType:    5,
				Secondary:      true,
			})
		}()
		wg.Wait()
		cancel()

		var allResults []*table.LSInsertSearchResult
		if primaryErr == nil && primaryResp != nil {
			allResults = append(allResults, primaryResp.LSInsertSearchResult...)
		}
		if secondaryErr == nil && secondaryResp != nil {
			allResults = append(allResults, secondaryResp.LSInsertSearchResult...)
		}
		if len(allResults) > 0 {
			m.mu.Lock()
			for _, sr := range allResults {
				if sr == nil {
					continue
				}
				switch sr.Type_ {
				case table.SearchTypeSectionHeader,
					table.SearchTypeGroup,
					table.SearchTypeCommunityMessagingThread,
					table.SearchTypeMedia,
					table.SearchTypeAttachment,
					table.SearchTypeLink,
					table.SearchTypeLocation:
					continue
				}
				id := sr.GetFBID()
				if id <= 0 {
					id, _ = strconv.ParseInt(sr.ResultId, 10, 64)
				}
				name := strings.TrimSpace(sr.GetName())
				if id <= 0 || id == userID || name == "" {
					continue
				}
				if m.contacts[id] == "" {
					m.contacts[id] = name
				}
				if avURL := strings.TrimSpace(sr.GetAvatarURL()); avURL != "" {
					m.applyContactAvatarLocked(id, []string{avURL})
				}
				if curRank, seen := searchRank[id]; !seen || sr.GlobalIndex < curRank {
					searchRank[id] = sr.GlobalIndex
				}
				sub := firstNonEmpty(strings.TrimSpace(sr.ContextLine), strings.TrimSpace(sr.SecondaryContextLine))
				sec := "contacts"
				if sr.IsViewerUnconnected || sr.Type_ == table.SearchTypeNonContact {
					sec = "more"
				}
				av := ""
				online := m.contactOnline[id]
				if th := m.threads[id]; th != nil {
					av = th.AvatarPath
					if th.Online {
						online = true
					}
					if th.LastActivityMs > lastActivity[id] {
						lastActivity[id] = th.LastActivityMs
					}
				}
				if online || (sec != "more" && lastActivity[id] > 0) {
					sec = "suggested"
				}
				if cur, exists := byID[id]; !exists {
					byID[id] = ContactView{
						ID:         id,
						Name:       name,
						AvatarPath: av,
						Subtitle:   sub,
						Online:     online,
						Section:    sec,
					}
				} else {
					if cur.AvatarPath == "" && av != "" {
						cur.AvatarPath = av
					}
					if cur.Subtitle == "" && sub != "" {
						cur.Subtitle = sub
					}
					if online {
						cur.Online = true
					}
					if cur.Section == "" || (cur.Section == "more" && sec != "more") {
						cur.Section = sec
					}
					byID[id] = cur
				}
			}
			m.mu.Unlock()
		}
	}

	sectionRank := func(s string) int {
		switch s {
		case "suggested":
			return 0
		case "contacts":
			return 1
		case "more":
			return 2
		default:
			return 1
		}
	}

	out := make([]ContactView, 0, len(byID))
	for _, c := range byID {
		out = append(out, c)
	}

	if foldedQ == "" {
		var suggested, contacts []ContactView
		for _, c := range out {
			if c.Section == "suggested" {
				suggested = append(suggested, c)
			} else {
				contacts = append(contacts, c)
			}
		}
		sort.Slice(suggested, func(i, j int) bool {
			if suggested[i].Online != suggested[j].Online {
				return suggested[i].Online
			}
			ai, aj := lastActivity[suggested[i].ID], lastActivity[suggested[j].ID]
			if ai != aj {
				return ai > aj
			}
			fi, fj := foldDiacritics(suggested[i].Name), foldDiacritics(suggested[j].Name)
			if fi != fj {
				return fi < fj
			}
			return suggested[i].ID < suggested[j].ID
		})
		if len(suggested) > 12 {
			for k := 12; k < len(suggested); k++ {
				suggested[k].Section = "contacts"
				contacts = append(contacts, suggested[k])
			}
			suggested = suggested[:12]
		}
		sort.Slice(contacts, func(i, j int) bool {
			fi, fj := foldDiacritics(contacts[i].Name), foldDiacritics(contacts[j].Name)
			if fi != fj {
				return fi < fj
			}
			return contacts[i].ID < contacts[j].ID
		})
		out = append(suggested, contacts...)
		if len(out) > 250 {
			out = out[:250]
		}
		return out, nil
	}

	sort.Slice(out, func(i, j int) bool {
		si, sj := sectionRank(out[i].Section), sectionRank(out[j].Section)
		if si != sj {
			return si < sj
		}
		pi := strings.HasPrefix(foldDiacritics(out[i].Name), foldedQ)
		pj := strings.HasPrefix(foldDiacritics(out[j].Name), foldedQ)
		if pi != pj {
			return pi
		}
		ri, hasRi := searchRank[out[i].ID]
		rj, hasRj := searchRank[out[j].ID]
		if hasRi != hasRj {
			return hasRi
		}
		if hasRi && ri != rj {
			return ri < rj
		}
		ai, aj := lastActivity[out[i].ID], lastActivity[out[j].ID]
		if ai != aj {
			return ai > aj
		}
		fi, fj := foldDiacritics(out[i].Name), foldDiacritics(out[j].Name)
		if fi != fj {
			return fi < fj
		}
		return out[i].ID < out[j].ID
	})
	if len(out) > 120 {
		out = out[:120]
	}
	return out, nil
}

// SearchMessages searches cached messages across all threads for query.
func (m *Manager) SearchMessages(query string, limit int) ([]MessageSearchResult, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	if limit <= 0 {
		limit = 30
	} else if limit > 50 {
		limit = 50
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if !m.loggedIn {
		return nil, ErrNotLoggedIn
	}
	if q == "" {
		return []MessageSearchResult{}, nil
	}
	var out []MessageSearchResult
	for tid, list := range m.messages {
		th := m.threads[tid]
		thName := ""
		thEnc := false
		if th != nil {
			thName = th.Name
			thEnc = th.Encrypted
		}
		for _, msg := range list {
			if msg == nil || msg.Kind == "unsent" {
				continue
			}
			if !strings.Contains(strings.ToLower(msg.Text), q) &&
				!strings.Contains(strings.ToLower(msg.FileName), q) &&
				!strings.Contains(strings.ToLower(msg.LinkTitle), q) {
				continue
			}
			snippet := strings.TrimSpace(msg.Text)
			if snippet == "" {
				snippet = messageSnippet(msg)
			}
			out = append(out, MessageSearchResult{
				ThreadID:    tid,
				ThreadName:  thName,
				Encrypted:   thEnc,
				MessageID:   msg.ID,
				SenderName:  msg.SenderName,
				Text:        snippet,
				TimestampMs: msg.TimestampMs,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].TimestampMs > out[j].TimestampMs
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// CallHistoryEntry summarizes a recent voice or video call from cached threads.
type CallHistoryEntry struct {
	ID          string `json:"id"`
	ThreadID    int64  `json:"thread_id"`
	ThreadName  string `json:"thread_name"`
	AvatarPath  string `json:"avatar_path,omitempty"`
	CallType    string `json:"call_type"`
	CallMissed  bool   `json:"call_missed,omitempty"`
	IsSelf      bool   `json:"is_self,omitempty"`
	Encrypted   bool   `json:"encrypted,omitempty"`
	Text        string `json:"text"`
	TimestampMs int64  `json:"timestamp_ms"`
}

// RecentCalls returns recent voice/video call messages across all threads, newest first.
func (m *Manager) RecentCalls(limit int) []CallHistoryEntry {
	if limit <= 0 {
		limit = 50
	} else if limit > 100 {
		limit = 100
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if !m.loggedIn {
		return []CallHistoryEntry{}
	}
	var out []CallHistoryEntry
	for tid, list := range m.messages {
		th := m.threads[tid]
		thName := ""
		thAvatar := ""
		thEnc := false
		if th != nil {
			thName = th.Name
			thAvatar = th.AvatarPath
			thEnc = th.Encrypted
		}
		for _, msg := range list {
			if msg == nil || (msg.Kind != "call" && msg.CallType == "") {
				continue
			}
			ct := msg.CallType
			if ct == "" {
				ct = "voice"
			}
			out = append(out, CallHistoryEntry{
				ID:          msg.ID,
				ThreadID:    tid,
				ThreadName:  thName,
				AvatarPath:  thAvatar,
				CallType:    ct,
				CallMissed:  msg.CallMissed,
				IsSelf:      msg.IsSelf,
				Encrypted:   thEnc,
				Text:        msg.Text,
				TimestampMs: msg.TimestampMs,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].TimestampMs > out[j].TimestampMs
	})
	if len(out) > limit {
		out = out[:limit]
	}
	if out == nil {
		return []CallHistoryEntry{}
	}
	return out
}

// CreateGroup creates a new Messenger group chat with participantIDs and optional name.
func (m *Manager) CreateGroup(ctx context.Context, participantIDs []int64, name string) (*Thread, error) {
	m.mu.RLock()
	if !m.loggedIn || !m.connected || m.cli == nil {
		m.mu.RUnlock()
		return nil, ErrNotConnected
	}
	cli := m.cli
	selfID := m.userID
	m.mu.RUnlock()

	seen := make(map[int64]bool)
	var participants []int64
	for _, id := range participantIDs {
		if id <= 0 || id == selfID || seen[id] {
			continue
		}
		seen[id] = true
		participants = append(participants, id)
	}
	if len(participants) < 2 {
		return nil, fmt.Errorf("%w: select at least 2 participants", ErrBadInput)
	}

	tmpThreadID := methods.GenerateEpochID()
	otid := methods.GenerateEpochID()
	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	resp, err := cli.ExecuteTasks(reqCtx, &socket.CreateGroupTask{
		Participants: participants,
		SendPayload: socket.CreateGroupPayload{
			ThreadID: tmpThreadID,
			OTID:     strconv.FormatInt(otid, 10),
			Source:   0,
			SendType: 8,
		},
	})
	cancel()
	if err != nil {
		return nil, err
	}
	if resp != nil && len(resp.LSIssueNewError) > 0 {
		issueErr := resp.LSIssueNewError[0]
		msg := firstNonEmpty(issueErr.ErrorMessage, issueErr.ErrorTitle, "failed to create group")
		return nil, errors.New(msg)
	}

	realThreadID := tmpThreadID
	if resp != nil && len(resp.LSReplaceOptimisticThread) > 0 && resp.LSReplaceOptimisticThread[0].ThreadKey2 > 0 {
		realThreadID = resp.LSReplaceOptimisticThread[0].ThreadKey2
	}
	if resp != nil {
		m.mu.Lock()
		m.ingestTableLocked(resp, false)
		m.mu.Unlock()
	}

	cleanName := strings.TrimSpace(name)
	if cleanName != "" && realThreadID > 0 {
		renCtx, renCancel := context.WithTimeout(ctx, 10*time.Second)
		renResp, renErr := cli.ExecuteTasks(renCtx, &socket.RenameThreadTask{
			ThreadKey:  realThreadID,
			ThreadName: cleanName,
			SyncGroup:  1,
		})
		renCancel()
		if renErr == nil && renResp != nil {
			m.mu.Lock()
			m.ingestTableLocked(renResp, false)
			m.mu.Unlock()
		}
	}

	m.mu.RLock()
	th := m.threads[realThreadID]
	var out Thread
	if th != nil {
		out = *th
	} else {
		fallback := cleanName
		if fallback == "" {
			fallback = "Group"
		}
		out = Thread{ID: realThreadID, Name: fallback}
	}
	m.mu.RUnlock()
	m.schedulePersistCacheSnapshot()
	return &out, nil
}

// BumpMessage pushes an existing message back to the bottom of an E2EE chat.
func (m *Manager) BumpMessage(ctx context.Context, threadID int64, messageID string) error {
	messageID = strings.TrimSpace(messageID)
	if threadID <= 0 || messageID == "" {
		return fmt.Errorf("%w: thread_id and message_id are required", ErrBadInput)
	}
	m.mu.Lock()
	if !m.loggedIn {
		m.mu.Unlock()
		return ErrNotLoggedIn
	}
	th, ok := m.threads[threadID]
	if !ok {
		m.mu.Unlock()
		return ErrThreadNotFound
	}
	if !th.Encrypted {
		m.mu.Unlock()
		return fmt.Errorf("%w: bump is only supported in E2EE chats", ErrBadInput)
	}
	var targetMsg *Message
	for _, msg := range m.messages[threadID] {
		if msg != nil && msg.ID == messageID {
			targetMsg = msg
			break
		}
	}
	if targetMsg == nil {
		m.mu.Unlock()
		return fmt.Errorf("%w: message not found", ErrBadInput)
	}
	if targetMsg.Kind == "unsent" || targetMsg.Kind == "call" {
		m.mu.Unlock()
		return fmt.Errorf("%w: cannot bump this message", ErrBadInput)
	}
	targetIsSelf := targetMsg.IsSelf
	targetSenderID := targetMsg.SenderID
	threadType := th.ThreadType
	selfID := m.userID
	selfName := m.userName
	m.mu.Unlock()

	server := waTypes.MessengerServer
	if threadType == int64(table.ENCRYPTED_OVER_WA_GROUP) {
		server = waTypes.GroupServer
	}
	chatJID := waTypes.JID{
		User:   strconv.FormatInt(threadID, 10),
		Server: server,
	}
	key := &waCommon.MessageKey{
		RemoteJID: proto.String(chatJID.String()),
		FromMe:    proto.Bool(targetIsSelf),
		ID:        proto.String(messageID),
	}
	if server == waTypes.GroupServer && !targetIsSelf && targetSenderID > 0 {
		part := waTypes.JID{User: strconv.FormatInt(targetSenderID, 10), Server: waTypes.MessengerServer}.String()
		key.Participant = proto.String(part)
	}
	waMsg := &waArmadilloApplication.Armadillo{
		Payload: &waArmadilloApplication.Armadillo_Payload{
			Payload: &waArmadilloApplication.Armadillo_Payload_Content{
				Content: &waArmadilloApplication.Armadillo_Content{
					Content: &waArmadilloApplication.Armadillo_Content_BumpExistingMessage_{
						BumpExistingMessage: &waArmadilloApplication.Armadillo_Content_BumpExistingMessage{
							Key: key,
						},
					},
				},
			},
		},
	}
	bumpID := strconv.FormatInt(methods.GenerateEpochID()&^(0x1f<<17), 10)
	if _, err := m.sendFBMessageWithRetry(ctx, chatJID, waMsg, nil, whatsmeow.SendRequestExtra{
		ID: bumpID,
	}); err != nil {
		return fmt.Errorf("send bump message: %w", err)
	}
	nowMs := time.Now().UnixMilli()
	bumped := &Message{
		ID:          bumpID,
		ThreadID:    threadID,
		SenderID:    selfID,
		SenderName:  selfName,
		IsSelf:      true,
		Text:        "Bumped a message",
		TimestampMs: nowMs,
	}
	m.mu.Lock()
	m.upsertMessageLocked(bumped, true)
	m.mu.Unlock()
	m.schedulePersistCacheSnapshot()
	return nil
}

// SetTyping updates typing presence for a thread.
func (m *Manager) SetTyping(ctx context.Context, threadID int64, typing bool) error {
	if threadID <= 0 {
		return fmt.Errorf("%w: invalid thread id", ErrBadInput)
	}
	m.mu.RLock()
	if !m.loggedIn {
		m.mu.RUnlock()
		return ErrNotLoggedIn
	}
	th := m.threads[threadID]
	isEncrypted := th != nil && th.Encrypted
	threadType := int64(0)
	if th != nil {
		threadType = th.ThreadType
	}
	cli := m.cli
	e2ee := m.e2eeCli
	e2eeReady := m.e2eeConnected
	connected := m.connected
	presenceVisible := m.presenceVisible
	m.mu.RUnlock()

	if !connected || !presenceVisible {
		return nil
	}
	if isEncrypted {
		if e2ee == nil || !e2eeReady {
			return nil
		}
		server := waTypes.MessengerServer
		if threadType == int64(table.ENCRYPTED_OVER_WA_GROUP) {
			server = waTypes.GroupServer
		}
		chatJID := waTypes.JID{
			User:   strconv.FormatInt(threadID, 10),
			Server: server,
		}
		state := waTypes.ChatPresencePaused
		if typing {
			state = waTypes.ChatPresenceComposing
		}
		_ = e2ee.SendChatPresence(ctx, chatJID, state, waTypes.ChatPresenceMediaText)
		return nil
	}
	if cli == nil {
		return nil
	}
	isGroup := int64(0)
	if !table.ThreadType(threadType).IsOneToOne() && threadType != 0 {
		isGroup = 1
	}
	isTyping := int64(0)
	if typing {
		isTyping = 1
	}
	_, _ = cli.ExecuteTasks(ctx, &socket.UpdatePresenceTask{
		ThreadKey:     threadID,
		IsGroupThread: isGroup,
		IsTyping:      isTyping,
		SyncGroup:     1,
		ThreadType:    threadType,
	})
	return nil
}

