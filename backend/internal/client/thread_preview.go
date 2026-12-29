package client

import "strings"

// Inbox previews are derived separately from the text used by replies and pins.
// Keep server snippets that describe a different message or a thread action.
func (m *Manager) threadPreviewLocked(th *Thread) string {
	raw := th.Snippet
	snippet := strings.TrimSpace(raw)

	list := m.messages[th.ID]
	if len(list) == 0 || list[len(list)-1] == nil {
		if standaloneLink(snippet) {
			return "[Link]"
		}
		return raw
	}
	last := list[len(list)-1]
	preview := inboxMessagePreview(last)
	if preview == "" {
		if standaloneLink(snippet) {
			return "[Link]"
		}
		return raw
	}
	if snippet == "" {
		if last.TimestampMs >= th.LastActivityMs {
			return preview
		}
		return raw
	}
	for _, value := range []string{messageSnippet(last), last.Text, last.LinkTitle, last.LinkURL} {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if snippet == value {
			return preview
		}
		if strings.HasSuffix(snippet, ": "+value) {
			return strings.TrimSuffix(snippet, value) + preview
		}
	}
	if last.TimestampMs >= th.LastActivityMs {
		prefix := ""
		if _, value, ok := strings.Cut(snippet, ": "); ok && genericMediaSnippet(value) {
			prefix = strings.TrimSuffix(snippet, value)
			snippet = value
		}
		if genericMediaSnippet(snippet) {
			return prefix + preview
		}
	}
	if standaloneLink(snippet) {
		return "[Link]"
	}
	return raw
}

func genericMediaSnippet(s string) bool {
	switch strings.ToLower(s) {
	case "[attachment]", "[photo]", "[image]", "[video]", "[gif]", "[sticker]", "[file]", "[link]", "[location]",
		"sent an attachment", "sent a photo", "sent an image", "sent a video", "sent a gif", "sent a sticker",
		"sent a file", "sent a link", "sent a voice message", "sent a location":
		return true
	}
	return false
}

func inboxMessagePreview(msg *Message) string {
	text := strings.Join(strings.Fields(msg.Text), " ")
	if isMediaPlaceholder(text) {
		text = ""
	}
	switch msg.Kind {
	case "unsent":
		return "Message unsent"
	case "call", "system", "poll":
		return ""
	}
	if isVoiceMessage(msg) {
		audio := *msg
		audio.Text = ""
		return messageSnippet(&audio)
	}

	mediaType := strings.ToLower(msg.FileMime)
	switch {
	case msg.Kind == "sticker" || strings.EqualFold(msg.Text, "[sticker]"):
		return "[Sticker]"
	case msg.Kind == "gif" || mediaType == "image/gif" || strings.HasSuffix(strings.ToLower(msg.ImagePath), ".gif"):
		return previewWithText("[GIF]", text)
	case msg.Kind == "video" || strings.HasPrefix(mediaType, "video/") || strings.EqualFold(msg.Text, "[E2EE video]"):
		return previewWithText("[Video]", text)
	case msg.Kind == "image" || msg.ImagePath != "" || strings.EqualFold(msg.Text, "[image]") || strings.EqualFold(msg.Text, "[E2EE image]"):
		return previewWithText("[Photo]", text)
	case msg.Kind == "file" || isAudioMessage(msg) || msg.FileName != "" || msg.FilePath != "":
		return previewWithText("[File]", msg.FileName)
	case msg.Kind == "location" || strings.HasPrefix(text, "[Location]"), strings.HasPrefix(text, "[Live location]"):
		text = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(text, "[Location]"), "[Live location]"))
		return previewWithText("[Location]", text)
	case msg.LinkURL != "" || msg.LinkTitle != "":
		if text == "" || text == strings.TrimSpace(msg.LinkTitle) || text == strings.TrimSpace(msg.LinkURL) || standaloneLink(text) {
			return "[Link]"
		}
		return text
	}
	return ""
}

func previewWithText(label, text string) string {
	if text == "" {
		return label
	}
	return label + " " + text
}

func standaloneLink(s string) bool {
	return (strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://")) && !strings.ContainsAny(s, " \n\t\r") && isValidHTTPURL(s)
}
