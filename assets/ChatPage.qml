import bb.cascades 1.4
import bb.cascades.pickers 1.0
import bb.multimedia 1.0
import bb.system 1.2
import Messenger 1.0

Page {
    id: chatPage
    actionBarVisibility: ChromeVisibility.Hidden
    property string boundThreadId: ""
    property string draftText: ""
    property bool hasDraftText: false
    property real pageWidth: ui.du(90)
    property real pageHeight: 720
    property real lastTouchY: 360
    property real reactPopupTop: 220
    property string reactTargetId: ""
    property bool reactTargetIsSelf: false
    property bool reactExpanded: false
    property bool attachMenuOpen: false
    property bool emojiPickerOpen: false
    property string votePollId: ""
    property string votePollQuestion: ""
    property string editTargetId: ""
    property string editTargetText: ""
    property string deleteTargetId: ""
    property bool deleteTargetIsSelf: false
    property string moreTargetId: ""
    property string moreTargetText: ""
    property variant moreTargetIndexPath: []
    property string forwardTargetId: ""
    property bool bulkSelectMode: false
    property int bulkSelectedCount: 0
    property int bulkSelfSelectedCount: 0
    property variant bulkForwardIds: []
    property variant emojiStyle
    property bool mentionOpen: false
    property variant pendingMentions: []
    property string playingAudioPath: ""
    property string playingAudioTitle: ""
    property bool voiceIsPlaying: false
    property real voiceProgress: 0.0
    property string voiceLiveTime: "0:00"
    property double audioSpeed: 1.0
    property bool voiceSeeking: false
    property bool showScrollBottomBtn: false
    property string reactionDetailMsgId: ""
    property string pendingVideoMsgId: ""
    property bool quickLikeHolding: false
    property int quickLikeLevel: 0

    signal backRequested()

    function cleanup() {
        chatPage.backRequested.disconnect(chatPage.stopVoiceInline);
        backend.messagesModel.itemUpdated.disconnect(chatPage.checkPendingVideo);
        backend.messagesModel.itemsChanged.disconnect(chatPage.checkPendingVideo);
        if (typeof emojiPicker !== "undefined" && emojiPicker && emojiPicker.cleanup) {
            emojiPicker.cleanup();
        }
        quickLikeTimer.stop();
        chatPage.quickLikeHolding = false;
        chatPage.quickLikeLevel = 0;
    }

    function scrollToNewestOnSend() {
        msgList.scrollToPosition(ScrollPosition.Beginning, ScrollAnimation.Smooth);
    }

    function cleanupChatSignals() {
        chatPage.stopVoiceInline();
        backend.messageSent.disconnect(chatPage.scrollToNewestOnSend);
        backend.audioPrepared.disconnect(chatPage.startPreparedVoice);
        backend.messagesModel.itemUpdated.disconnect(chatPage.checkPendingVideo);
        backend.messagesModel.itemsChanged.disconnect(chatPage.checkPendingVideo);
    }

    onCreationCompleted: {
        chatPage.backRequested.connect(chatPage.cleanupChatSignals);
        backend.messageSent.connect(chatPage.scrollToNewestOnSend);
        backend.audioPrepared.connect(chatPage.startPreparedVoice);
        backend.messagesModel.itemUpdated.connect(chatPage.checkPendingVideo);
        backend.messagesModel.itemsChanged.connect(chatPage.checkPendingVideo);
    }

    onBoundThreadIdChanged: {
        if (boundThreadId && boundThreadId.length > 0 && chatPage.editTargetId.length === 0) {
            var saved = backend.draftForThread(boundThreadId);
            if (saved && saved.length > 0) {
                composer.text = saved;
                chatPage.draftText = saved;
                chatPage.hasDraftText = true;
            }
        }
    }

    shortcuts: [
        Shortcut {
            key: "t"
            enabled: !composer.focused && !forwardSheet.opened && !createPollSheet.opened && !pollVoteSheet.opened && !chatPage.bulkSelectMode && !chatPage.emojiPickerOpen && !mediaPreviewSheet.opened && !locationSheet.opened
            onTriggered: {
                msgList.scrollToPosition(ScrollPosition.Beginning, ScrollAnimation.Smooth);
            }
        },
        Shortcut {
            key: "b"
            enabled: !composer.focused && !forwardSheet.opened && !createPollSheet.opened && !pollVoteSheet.opened && !chatPage.bulkSelectMode && !chatPage.emojiPickerOpen && !mediaPreviewSheet.opened && !locationSheet.opened
            onTriggered: {
                msgList.scrollToPosition(ScrollPosition.End, ScrollAnimation.Smooth);
            }
        },
        Shortcut {
            key: "r"
            enabled: !composer.focused && !forwardSheet.opened && !createPollSheet.opened && !pollVoteSheet.opened && !chatPage.bulkSelectMode && !chatPage.emojiPickerOpen && !mediaPreviewSheet.opened && !locationSheet.opened
            onTriggered: {
                composer.requestFocus();
            }
        }
    ]

    function updateReactPopupTop() {
        var estH = chatPage.reactExpanded ? ui.du(35.0) : ui.du(9.2);
        var safeTop = ui.du(10.5);
        var safeBottom = ui.du(11.0);
        var maxTop = Math.max(safeTop, chatPage.pageHeight - estH - safeBottom);
        var y = chatPage.lastTouchY - estH - ui.du(2.5);
        if (y < safeTop) {
            y = chatPage.lastTouchY + ui.du(3.0);
        }
        if (y < safeTop) {
            y = safeTop;
        } else if (y > maxTop) {
            y = maxTop;
        }
        chatPage.reactPopupTop = Math.round(y);
    }

    function openReactBar(messageId, isSelf, msgKind) {
        if (!messageId || messageId.length === 0 || msgKind == "unsent" || msgKind == "call") {
            return;
        }
        chatPage.reactTargetId = messageId;
        chatPage.reactTargetIsSelf = !!isSelf;
        chatPage.reactExpanded = false;
        chatPage.updateReactPopupTop();
    }

    function closeReactBar() {
        chatPage.reactTargetId = "";
        chatPage.reactExpanded = false;
    }

    function pickReaction(emoji) {
        var mid = chatPage.reactTargetId;
        chatPage.closeReactBar();
        if (mid && mid.length > 0 && emoji && emoji.length > 0) {
            backend.reactMessage(mid, emoji);
        }
    }

    function clearComposer() {
        composer.text = "";
        chatPage.draftText = "";
        chatPage.hasDraftText = false;
        chatPage.mentionOpen = false;
        chatPage.pendingMentions = [];
        mentionModel.clear();
        if (chatPage.boundThreadId.length > 0) {
            backend.saveDraft(chatPage.boundThreadId, "");
        }
        composer.requestFocus();
    }

    function foldMentionText(s) {
        var out = ("" + (s || "")).toLowerCase();
        out = out.replace(/[\u00E0\u00E1\u1EA1\u1EA3\u00E3\u00E2\u1EA7\u1EA5\u1EAD\u1EA9\u1EAB\u0103\u1EB1\u1EAF\u1EB7\u1EB3\u1EB5]/g, "a");
        out = out.replace(/[\u00E8\u00E9\u1EB9\u1EBB\u1EBD\u00EA\u1EC1\u1EBF\u1EC7\u1EC3\u1EC5]/g, "e");
        out = out.replace(/[\u00EC\u00ED\u1ECB\u1EC9\u0129]/g, "i");
        out = out.replace(/[\u00F2\u00F3\u1ECD\u1ECF\u00F5\u00F4\u1ED3\u1ED1\u1ED9\u1ED5\u1ED7\u01A1\u1EDD\u1EDB\u1EE3\u1EDF\u1EE1]/g, "o");
        out = out.replace(/[\u00F9\u00FA\u1EE5\u1EE7\u0169\u01B0\u1EEB\u1EE9\u1EF1\u1EED\u1EEF]/g, "u");
        out = out.replace(/[\u1EF3\u00FD\u1EF5\u1EF7\u1EF9]/g, "y");
        out = out.replace(/\u0111/g, "d");
        return out;
    }

    function updateMentionSuggestions(txt) {
        mentionModel.clear();
        if (!backend.activeThreadIsGroup || !txt) {
            chatPage.mentionOpen = false;
            return;
        }
        var m = /(?:^|\s)@([^\s@]*)$/.exec(txt);
        if (!m) {
            chatPage.mentionOpen = false;
            return;
        }
        var q = chatPage.foldMentionText(m[1]);
        var parts = backend.activeThreadParticipants;
        var added = 0;
        if (q.length === 0 || "everyone".indexOf(q) >= 0 || "all".indexOf(q) >= 0 || "moi".indexOf(q) >= 0) {
            mentionModel.append({ "id": 0, "name": "everyone", "mention_type": "t" });
            added++;
        }
        for (var i = 0; i < parts.length && added < 10; ++i) {
            var p = parts[i];
            if (!p || p.is_self || !p.name) {
                continue;
            }
            if (q.length === 0 || chatPage.foldMentionText(p.name).indexOf(q) >= 0) {
                mentionModel.append(p);
                added++;
            }
        }
        chatPage.mentionOpen = added > 0;
    }

    function applyMention(item) {
        var name = item && item.name ? ("" + item.name) : "";
        if (name.length === 0) {
            return;
        }
        var cur = composer.text || "";
        var m = /(^|\s)@[^\s@]*$/.exec(cur);
        var updated = cur.replace(/(^|\s)@[^\s@]*$/, "$1@" + name + " ");
        if (m) {
            var offset = m.index + m[1].length;
            var mentionStr = "@" + name;
            var list = chatPage.pendingMentions ? chatPage.pendingMentions.slice(0) : [];
            list.push({
                "id": Number(item.id || 0),
                "offset": offset,
                "length": mentionStr.length,
                "type": item.mention_type ? ("" + item.mention_type) : "p"
            });
            chatPage.pendingMentions = list;
        }
        composer.text = updated;
        chatPage.draftText = updated;
        chatPage.hasDraftText = updated.trim().length > 0;
        chatPage.mentionOpen = false;
        mentionModel.clear();
        if (chatPage.boundThreadId.length > 0 && chatPage.editTargetId.length === 0) {
            backend.saveDraft(chatPage.boundThreadId, updated);
        }
        composer.requestFocus();
    }

    function openPin() {
        var sheet = pinSheetDef.createObject();
        sheet.open();
    }

    function openThreadInfo() {
        var sheet = threadInfoSheetDef.createObject();
        sheet.emojiStyle = chatPage.emojiStyle;
        sheet.unlockPinRequested.connect(chatPage.openPin);
        sheet.openImageRequested.connect(chatPage.openImage);
        sheet.jumpToMessageRequested.connect(chatPage.jumpToMessage);
        sheet.open();
    }

    function openImage(url) {
        if (!url || url.length == 0) {
            return;
        }
        var shared = backend.activeThreadSharedItems("photos");
        var urls = [];
        for (var i = 0; i < shared.length; ++i) {
            var it = shared[i];
            if (it && !it.is_video && it.image_url && it.image_url.length > 0) {
                urls.push("" + it.image_url);
            }
        }
        var sheet = imageViewerDef.createObject();
        sheet.setGallery(url, urls);
        sheet.open();
    }

    function openVideoPlayer(path, name, mime) {
        if (!path || path.length == 0) {
            return;
        }
        var sheet = videoPlayerDef.createObject();
        sheet.setVideo(path, name || "", mime || "");
        sheet.open();
    }

    function requestVideoPlay(msgId, filePath, fileMime) {
        if (filePath && filePath.length > 0) {
            chatPage.pendingVideoMsgId = "";
            chatPage.openVideoPlayer(filePath, "", fileMime || "");
        } else {
            chatPage.pendingVideoMsgId = msgId ? ("" + msgId) : "";
        }
    }

    function checkPendingVideo() {
        if (chatPage.pendingVideoMsgId.length === 0) {
            return;
        }
        var n = backend.messagesModel.size();
        for (var i = 0; i < n; ++i) {
            var it = backend.messagesModel.value(i);
            if (it && ("" + it.id) === chatPage.pendingVideoMsgId) {
                if (it.file_path && it.file_path.length > 0) {
                    chatPage.pendingVideoMsgId = "";
                    chatPage.openVideoPlayer(it.file_path, "", it.file_mime || "");
                }
                return;
            }
        }
    }

    function openPollVoteSheet(pollId, question, options) {
        if (!pollId || pollId.length === 0 || !options || options.length === 0) {
            return;
        }
        chatPage.votePollId = "" + pollId;
        chatPage.votePollQuestion = question ? ("" + question) : "";
        pollOptionsModel.clear();
        for (var i = 0; i < options.length; i++) {
            var opt = options[i];
            if (!opt) {
                continue;
            }
            pollOptionsModel.append({
                "id": "" + opt.id,
                "text": opt.text ? ("" + opt.text) : "",
                "votes": opt.votes ? opt.votes : 0,
                "selected": !!opt.selected
            });
        }
        pollVoteSheet.open();
    }

    function cancelEdit() {
        chatPage.editTargetId = "";
        chatPage.editTargetText = "";
    }

    function startEdit(messageId, msgText) {
        if (!messageId || messageId.length === 0 || !msgText || msgText.length === 0) {
            return;
        }
        backend.clearReplyTarget();
        chatPage.editTargetId = "" + messageId;
        chatPage.editTargetText = "" + msgText;
        composer.text = chatPage.editTargetText;
        chatPage.draftText = chatPage.editTargetText;
        chatPage.hasDraftText = true;
        composer.requestFocus();
    }

    function rebuildForwardModel(query) {
        forwardModel.clear();
        var q = query ? chatPage.foldMentionText(("" + query).trim()) : "";
        var all = backend.allThreadsList();
        for (var i = 0; i < all.length; i++) {
            var th = all[i];
            if (!th || !th.id || th.id == backend.activeThreadId) {
                continue;
            }
            var nm = th.name ? ("" + th.name).trim() : "";
            if (nm.length === 0 || /^thread(\s|\d|$)/i.test(nm) || /^\d+$/.test(nm)) {
                continue;
            }
            if (q.length === 0 || chatPage.foldMentionText(nm).indexOf(q) >= 0) {
                forwardModel.append({
                    "id": "" + th.id,
                    "name": nm,
                    "avatar_url": th.avatar_url ? ("" + th.avatar_url) : "",
                    "initials": th.initials ? ("" + th.initials) : (nm.length > 0 ? nm.charAt(0).toUpperCase() : "?"),
                    "avatar_color": th.avatar_color ? ("" + th.avatar_color) : "#0084FF"
                });
            }
        }
    }

    function openForwardSheet(messageId) {
        if (!messageId || messageId.length === 0) {
            return;
        }
        chatPage.bulkForwardIds = [];
        chatPage.forwardTargetId = "" + messageId;
        forwardSearchField.text = "";
        chatPage.rebuildForwardModel("");
        forwardSheet.open();
    }

    function getSelectedMessages() {
        var sel = msgList.selectionList();
        var items = [];
        for (var i = 0; i < sel.length; ++i) {
            var idx = sel[i];
            var d = msgList.dataModel.data(idx);
            if (d && (!d.row_type || d.row_type == "msg") && d.id && d.id.length > 0 && d.kind != "unsent") {
                items.push({
                    "row": (idx && idx.length > 0) ? idx[0] : 0,
                    "id": "" + d.id,
                    "text": d.text ? ("" + d.text) : "",
                    "sender_name": d.sender_name ? ("" + d.sender_name) : "",
                    "is_self": !!d.is_self,
                    "kind": d.kind ? ("" + d.kind) : ""
                });
            }
        }
        // BottomToTop model: higher index is older, so descending row gives chronological order.
        items.sort(function(a, b) {
            return b.row - a.row;
        });
        return items;
    }

    function updateBulkCounts() {
        var msgs = chatPage.getSelectedMessages();
        var selfCount = 0;
        for (var i = 0; i < msgs.length; ++i) {
            if (msgs[i].is_self) {
                selfCount++;
            }
        }
        chatPage.bulkSelectedCount = msgs.length;
        chatPage.bulkSelfSelectedCount = selfCount;
    }

    function enterBulkSelect(indexPath) {
        chatPage.closeReactBar();
        chatPage.attachMenuOpen = false;
        chatPage.emojiPickerOpen = false;
        chatPage.bulkSelectMode = true;
        msgList.clearSelection();
        if (indexPath && indexPath.length > 0) {
            msgList.select(indexPath, true);
        }
        chatPage.updateBulkCounts();
    }

    function exitBulkSelect() {
        msgList.clearSelection();
        chatPage.bulkSelectedCount = 0;
        chatPage.bulkSelfSelectedCount = 0;
        chatPage.bulkForwardIds = [];
        chatPage.bulkSelectMode = false;
    }

    function bulkCopySelected() {
        var msgs = chatPage.getSelectedMessages();
        var parts = [];
        for (var i = 0; i < msgs.length; ++i) {
            if (msgs[i].text.length > 0) {
                parts.push(msgs[i]);
            }
        }
        if (parts.length === 0) {
            return;
        }
        if (parts.length === 1) {
            backend.copyText(parts[0].text);
        } else {
            var lines = [];
            for (var j = 0; j < parts.length; ++j) {
                var who = parts[j].is_self ? backend.i18n.youWord : parts[j].sender_name;
                lines.push((who.length > 0 ? (who + ": ") : "") + parts[j].text);
            }
            backend.copyText(lines.join("\n"));
        }
        chatPage.exitBulkSelect();
    }

    function bulkForwardSelected() {
        var msgs = chatPage.getSelectedMessages();
        var ids = [];
        for (var i = 0; i < msgs.length; ++i) {
            if (msgs[i].kind != "call" && msgs[i].kind != "poll") {
                ids.push(msgs[i].id);
            }
        }
        if (ids.length === 0) {
            return;
        }
        chatPage.bulkForwardIds = ids;
        chatPage.forwardTargetId = "";
        forwardSearchField.text = "";
        chatPage.rebuildForwardModel("");
        forwardSheet.open();
    }

    function bulkUnsendSelected() {
        var msgs = chatPage.getSelectedMessages();
        var ids = [];
        for (var i = 0; i < msgs.length; ++i) {
            if (msgs[i].is_self) {
                ids.push(msgs[i].id);
            }
        }
        if (ids.length === 0) {
            return;
        }
        backend.bulkUnsendMessages(ids);
        chatPage.exitBulkSelect();
    }

    function submitText() {
        chatPage.emojiPickerOpen = false;
        var val = chatPage.draftText.length > 0 ? chatPage.draftText : composer.text;
        if (val && val.trim().length > 0 && backend.connected) {
            if (chatPage.editTargetId.length > 0) {
                backend.editMessage(chatPage.editTargetId, val);
                chatPage.cancelEdit();
                chatPage.clearComposer();
            } else {
                var mentions = chatPage.pendingMentions;
                chatPage.clearComposer();
                backend.sendMessageWithMentions(val, mentions);
                composer.requestFocus();
            }
        }
    }

    function sendQuickLike(hotSize) {
        if (backend.connected) {
            backend.sendQuickEmoji(backend.activeThreadCustomEmoji, hotSize || 0);
        }
    }

    function jumpToMessage(msgId) {
        var idx = backend.findMessageRowIndex(msgId);
        if (idx >= 0) {
            msgList.scrollToItem([idx], ScrollAnimation.Smooth);
        }
    }

    function formatVoiceMs(ms) {
        var total = Math.floor((ms || 0) / 1000);
        if (total < 0) {
            total = 0;
        }
        var m = Math.floor(total / 60);
        var s = total % 60;
        return m + ":" + (s < 10 ? "0" : "") + s;
    }

    function startPreparedVoice(rawPath, title, uri) {
        if (!uri || uri.length === 0) {
            return;
        }
        var cleanTitle = (title && ("" + title).trim().length > 0) ? ("" + title).trim() : "";
        var lowerT = cleanTitle.toLowerCase();
        if (cleanTitle.length === 0 || lowerT.indexOf("voice_note") === 0 || lowerT.indexOf("voicenote") === 0 || lowerT === "audio.ogg" || lowerT === "audio.m4a") {
            cleanTitle = backend.i18n.voiceMessage;
        }
        chatPage.playingAudioPath = rawPath;
        chatPage.playingAudioTitle = cleanTitle;
        chatPage.voiceProgress = 0.0;
        chatPage.voiceLiveTime = "0:00";
        chatPage.voiceIsPlaying = true;
        voicePlayer.stop();
        voicePlayer.reset();
        voicePlayer.sourceUrl = uri;
        voicePlayer.play();
    }

    function playVoiceInline(path, title) {
        var raw = path ? ("" + path).trim() : "";
        if (raw.length === 0) {
            return;
        }
        backend.preparePlayableAudioAsync(raw, title ? ("" + title) : "");
    }

    function toggleVoicePlayPause() {
        if (voicePlayer.mediaState === MediaState.Started) {
            voicePlayer.pause();
        } else {
            if (typeof voicePlayer.setSpeed === "function") {
                voicePlayer.setSpeed(chatPage.audioSpeed);
            }
            voicePlayer.play();
        }
    }

    function cycleVoiceSpeed() {
        if (chatPage.audioSpeed < 1.25) {
            chatPage.audioSpeed = 1.5;
        } else if (chatPage.audioSpeed < 1.75) {
            chatPage.audioSpeed = 2.0;
        } else {
            chatPage.audioSpeed = 1.0;
        }
        if (typeof voicePlayer.setSpeed === "function") {
            voicePlayer.setSpeed(chatPage.audioSpeed);
        }
    }

    function openReactionDetails(msgId) {
        if (!msgId || msgId.length === 0) {
            return;
        }
        chatPage.reactionDetailMsgId = msgId;
        reactionDetailsModel.clear();
        var list = backend.messageReactionDetails(msgId);
        if (list && list.length > 0) {
            reactionDetailsModel.append(list);
            reactionDetailsSheet.open();
        }
    }

    function toggleVoicePreview() {
        var p = backend.voicePreviewPath;
        if (!p || p.length === 0) {
            return;
        }
        if (chatPage.playingAudioPath === p) {
            chatPage.toggleVoicePlayPause();
        } else {
            chatPage.playVoiceInline(p, backend.i18n.previewVoice);
        }
    }

    function stopVoiceInline() {
        voicePlayer.stop();
        voicePlayer.reset();
        chatPage.playingAudioPath = "";
        chatPage.playingAudioTitle = "";
        chatPage.voiceIsPlaying = false;
        chatPage.voiceProgress = 0.0;
        chatPage.voiceLiveTime = "0:00";
    }

    Container {
        horizontalAlignment: HorizontalAlignment.Fill
        verticalAlignment: VerticalAlignment.Fill
        background: Color.create(backend.pageBg)
        layout: DockLayout {
        }
        attachedObjects: [
            LayoutUpdateHandler {
                onLayoutFrameChanged: {
                    if (layoutFrame.width > 0) {
                        chatPage.pageWidth = layoutFrame.width;
                    }
                    if (layoutFrame.height > 0) {
                        chatPage.pageHeight = layoutFrame.height;
                    }
                }
            }
        ]

        Container {
            horizontalAlignment: HorizontalAlignment.Fill
            verticalAlignment: VerticalAlignment.Fill
            layout: StackLayout {
                orientation: LayoutOrientation.TopToBottom
            }

        // Messenger Top Header Bar: Back + Tappable Profile + Call + Info
        Container {
            horizontalAlignment: HorizontalAlignment.Fill
            minHeight: ui.du(10.0)
            background: Color.create(backend.composerBarBg)
            leftPadding: ui.du(1.2)
            rightPadding: ui.du(1.0)
            topPadding: ui.du(0.9)
            bottomPadding: ui.du(0.9)
            layout: StackLayout {
                orientation: LayoutOrientation.LeftToRight
            }

            // Back button
            Container {
                preferredWidth: ui.du(7.4)
                preferredHeight: ui.du(7.4)
                verticalAlignment: VerticalAlignment.Center
                focusPolicy: FocusPolicy.Key
                layout: DockLayout {
                }
                gestureHandlers: [
                    TapHandler {
                        onTapped: {
                            chatPage.backRequested();
                        }
                    }
                ]
                keyListeners: [
                    KeyListener {
                        onKeyReleased: {
                            if (event.key == 13 || event.key == 10) {
                                chatPage.backRequested();
                            }
                        }
                    }
                ]
                ImageView {
                    imageSource: "asset:///icons/ic_back.png"
                    filterColor: Color.create("#0084FF")
                    loadEffect: ImageViewLoadEffect.None
                    preferredWidth: ui.du(5.4)
                    preferredHeight: ui.du(5.4)
                    horizontalAlignment: HorizontalAlignment.Center
                    verticalAlignment: VerticalAlignment.Center
                }
            }

            // Tappable Profile Area (Avatar + Name + Status -> Chat Info Sheet)
            Container {
                layoutProperties: StackLayoutProperties {
                    spaceQuota: 1
                }
                verticalAlignment: VerticalAlignment.Center
                focusPolicy: FocusPolicy.Key
                layout: StackLayout {
                    orientation: LayoutOrientation.LeftToRight
                }
                gestureHandlers: [
                    TapHandler {
                        onTapped: {
                            chatPage.openThreadInfo();
                        }
                    }
                ]
                keyListeners: [
                    KeyListener {
                        onKeyReleased: {
                            if (event.key == 13 || event.key == 10) {
                                chatPage.openThreadInfo();
                            }
                        }
                    }
                ]

                Container {
                    preferredWidth: ui.du(6.4)
                    preferredHeight: ui.du(6.4)
                    verticalAlignment: VerticalAlignment.Center
                    layout: DockLayout {
                    }

                    Container {
                        visible: backend.activeThreadAvatarUrl.length == 0
                        horizontalAlignment: HorizontalAlignment.Fill
                        verticalAlignment: VerticalAlignment.Fill
                        layout: DockLayout {
                        }
                        ImageView {
                            imageSource: "asset:///icons/circle.png"
                            filterColor: backend.activeThreadAvatarBg.length > 0 ? Color.create(backend.activeThreadAvatarBg) : Color.create("#0084FF")
                            loadEffect: ImageViewLoadEffect.None
                            horizontalAlignment: HorizontalAlignment.Fill
                            verticalAlignment: VerticalAlignment.Fill
                        }
                        Label {
                            horizontalAlignment: HorizontalAlignment.Center
                            verticalAlignment: VerticalAlignment.Center
                            text: backend.activeThreadInitials
                            textStyle {
                                fontSize: FontSize.Medium
                                fontWeight: FontWeight.Bold
                                color: Color.White
                            }
                        }
                    }

                    Container {
                        visible: backend.activeThreadAvatarUrl.length > 0
                        horizontalAlignment: HorizontalAlignment.Fill
                        verticalAlignment: VerticalAlignment.Fill
                        ImageView {
                            imageSource: backend.activeThreadAvatarUrl
                            loadEffect: ImageViewLoadEffect.None
                            scalingMethod: ScalingMethod.AspectFit
                            horizontalAlignment: HorizontalAlignment.Fill
                            verticalAlignment: VerticalAlignment.Fill
                        }
                    }

                    ImageView {
                        visible: backend.lightMode
                        imageSource: "asset:///icons/avatar_ring.png"
                        filterColor: Color.create("#D1D5DB")
                        loadEffect: ImageViewLoadEffect.None
                        horizontalAlignment: HorizontalAlignment.Fill
                        verticalAlignment: VerticalAlignment.Fill
                    }

                    Container {
                        visible: backend.activeThreadOnline
                        horizontalAlignment: HorizontalAlignment.Right
                        verticalAlignment: VerticalAlignment.Bottom
                        preferredWidth: ui.du(2.0)
                        preferredHeight: ui.du(2.0)
                        layout: DockLayout {
                        }
                        ImageView {
                            imageSource: "asset:///icons/circle.png"
                            filterColor: Color.create(backend.composerBarBg)
                            loadEffect: ImageViewLoadEffect.None
                            horizontalAlignment: HorizontalAlignment.Fill
                            verticalAlignment: VerticalAlignment.Fill
                        }
                        ImageView {
                            imageSource: "asset:///icons/circle.png"
                            filterColor: Color.create("#22C55E")
                            loadEffect: ImageViewLoadEffect.None
                            preferredWidth: ui.du(1.4)
                            preferredHeight: ui.du(1.4)
                            horizontalAlignment: HorizontalAlignment.Center
                            verticalAlignment: VerticalAlignment.Center
                        }
                    }
                }

                Container {
                    leftPadding: ui.du(1.4)
                    rightPadding: ui.du(0.8)
                    verticalAlignment: VerticalAlignment.Center
                    layoutProperties: StackLayoutProperties {
                        spaceQuota: 1
                    }
                    layout: StackLayout {
                        orientation: LayoutOrientation.TopToBottom
                    }

                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        layout: StackLayout {
                            orientation: LayoutOrientation.LeftToRight
                        }

                        Label {
                            text: backend.activeThreadName
                            textFormat: TextFormat.Plain
                            multiline: false
                            topMargin: 0
                            bottomMargin: 0
                            verticalAlignment: VerticalAlignment.Center
                            textStyle {
                                base: chatPage.emojiStyle
                                fontSize: FontSize.Large
                                fontWeight: FontWeight.Bold
                                color: Color.create(backend.primaryText)
                            }
                        }

                        Container {
                            visible: backend.activeThreadEncrypted
                            leftPadding: ui.du(0.6)
                            verticalAlignment: VerticalAlignment.Center
                            ImageView {
                                imageSource: "asset:///icons/ic_lock.png"
                                filterColor: Color.create(backend.secondaryText)
                                loadEffect: ImageViewLoadEffect.None
                                preferredWidth: ui.du(2.4)
                                preferredHeight: ui.du(2.4)
                            }
                        }
                    }

                    Label {
                        text: backend.activeThreadStatusText
                        topMargin: ui.du(0.1)
                        bottomMargin: 0
                        textStyle {
                            fontSize: FontSize.XSmall
                            color: backend.activeThreadTypingText.length > 0 ? Color.create("#0084FF") : (backend.activeThreadOnline ? Color.create("#22C55E") : Color.create(backend.secondaryText))
                        }
                    }
                }
            }

            // Top Call Button
            Container {
                visible: backend.activeThreadCanCall
                opacity: (backend.connected && !backend.callActive) ? 1.0 : 0.4
                preferredWidth: ui.du(7.8)
                preferredHeight: ui.du(7.8)
                verticalAlignment: VerticalAlignment.Center
                focusPolicy: FocusPolicy.Key
                layout: DockLayout {
                }
                gestureHandlers: [
                    TapHandler {
                        onTapped: {
                            if (backend.connected && !backend.callActive) {
                                backend.startCall();
                            }
                        }
                    }
                ]
                keyListeners: [
                    KeyListener {
                        onKeyReleased: {
                            if ((event.key == 13 || event.key == 10) && backend.connected && !backend.callActive) {
                                backend.startCall();
                            }
                        }
                    }
                ]
                ImageView {
                    imageSource: "asset:///icons/circle.png"
                    filterColor: Color.create(backend.surfaceBg)
                    loadEffect: ImageViewLoadEffect.None
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                }
                ImageView {
                    imageSource: "asset:///icons/ic_call.png"
                    filterColor: Color.create("#0084FF")
                    loadEffect: ImageViewLoadEffect.None
                    preferredWidth: ui.du(5.8)
                    preferredHeight: ui.du(5.8)
                    horizontalAlignment: HorizontalAlignment.Center
                    verticalAlignment: VerticalAlignment.Center
                }
            }

            // Top Video Call Button
            Container {
                visible: backend.activeThreadCanCall
                leftMargin: ui.du(0.8)
                opacity: (backend.connected && !backend.callActive) ? 1.0 : 0.4
                preferredWidth: ui.du(7.8)
                preferredHeight: ui.du(7.8)
                verticalAlignment: VerticalAlignment.Center
                focusPolicy: FocusPolicy.Key
                layout: DockLayout {
                }
                gestureHandlers: [
                    TapHandler {
                        onTapped: {
                            if (backend.connected && !backend.callActive) {
                                backend.startCall("video");
                            }
                        }
                    }
                ]
                keyListeners: [
                    KeyListener {
                        onKeyReleased: {
                            if ((event.key == 13 || event.key == 10) && backend.connected && !backend.callActive) {
                                backend.startCall("video");
                            }
                        }
                    }
                ]
                ImageView {
                    imageSource: "asset:///icons/circle.png"
                    filterColor: Color.create(backend.surfaceBg)
                    loadEffect: ImageViewLoadEffect.None
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                }
                ImageView {
                    imageSource: "asset:///icons/ic_video_call.png"
                    filterColor: Color.create("#0084FF")
                    loadEffect: ImageViewLoadEffect.None
                    preferredWidth: ui.du(5.4)
                    preferredHeight: ui.du(5.4)
                    horizontalAlignment: HorizontalAlignment.Center
                    verticalAlignment: VerticalAlignment.Center
                }
            }

            // Top Info Button
            Container {
                leftMargin: ui.du(0.8)
                preferredWidth: ui.du(7.8)
                preferredHeight: ui.du(7.8)
                verticalAlignment: VerticalAlignment.Center
                focusPolicy: FocusPolicy.Key
                layout: DockLayout {
                }
                gestureHandlers: [
                    TapHandler {
                        onTapped: {
                            chatPage.openThreadInfo();
                        }
                    }
                ]
                keyListeners: [
                    KeyListener {
                        onKeyReleased: {
                            if (event.key == 13 || event.key == 10) {
                                chatPage.openThreadInfo();
                            }
                        }
                    }
                ]
                ImageView {
                    imageSource: "asset:///icons/circle.png"
                    filterColor: Color.create(backend.surfaceBg)
                    loadEffect: ImageViewLoadEffect.None
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                }
                ImageView {
                    imageSource: "asset:///icons/ic_info.png"
                    filterColor: Color.create("#0084FF")
                    loadEffect: ImageViewLoadEffect.None
                    preferredWidth: ui.du(5.8)
                    preferredHeight: ui.du(5.8)
                    horizontalAlignment: HorizontalAlignment.Center
                    verticalAlignment: VerticalAlignment.Center
                }
            }
        }

        Container {
            horizontalAlignment: HorizontalAlignment.Fill
            preferredHeight: backend.lightMode ? ui.px(2) : ui.px(1)
            background: Color.create(backend.dividerColor)
        }

        Container {
            visible: backend.busy
            horizontalAlignment: HorizontalAlignment.Fill
            topPadding: ui.du(0.8)
            bottomPadding: ui.du(0.8)
            Container {
                horizontalAlignment: HorizontalAlignment.Center
                ActivityIndicator {
                    running: backend.busy
                    preferredWidth: ui.du(4)
                    preferredHeight: ui.du(4)
                }
            }
        }

        CallBanner {
        }

        Container {
            visible: backend.activeThreadPinnedText.length > 0
            horizontalAlignment: HorizontalAlignment.Fill
            background: Color.create(backend.surfaceBg)
            leftPadding: ui.du(1.6)
            rightPadding: ui.du(1.6)
            topPadding: ui.du(0.7)
            bottomPadding: ui.du(0.7)
            layout: StackLayout {
                orientation: LayoutOrientation.LeftToRight
            }
            gestureHandlers: [
                TapHandler {
                    onTapped: {
                        if (backend.activeThreadPinnedId.length > 0) {
                            chatPage.jumpToMessage(backend.activeThreadPinnedId);
                        }
                    }
                }
            ]
            ImageView {
                imageSource: "asset:///icons/ic_info.png"
                filterColor: backend.activeThreadAccentColor.length > 0 ? Color.create(backend.activeThreadAccentColor) : Color.create("#0084FF")
                loadEffect: ImageViewLoadEffect.None
                preferredWidth: ui.du(3.2)
                preferredHeight: ui.du(3.2)
                rightMargin: ui.du(1.0)
                verticalAlignment: VerticalAlignment.Center
            }
            Container {
                layoutProperties: StackLayoutProperties {
                    spaceQuota: 1
                }
                layout: StackLayout {
                    orientation: LayoutOrientation.TopToBottom
                }
                Label {
                    text: backend.i18n.pinnedMessage + (backend.activeThreadPinnedSender.length > 0 ? (" · " + backend.activeThreadPinnedSender) : "")
                    topMargin: 0
                    bottomMargin: 0
                    textStyle {
                        fontSize: FontSize.XXSmall
                        fontWeight: FontWeight.Bold
                        color: Color.create("#0084FF")
                    }
                }
                Label {
                    text: backend.activeThreadPinnedText
                    multiline: false
                    topMargin: 0
                    bottomMargin: 0
                    textStyle {
                        base: chatPage.emojiStyle
                        fontSize: FontSize.XSmall
                        color: Color.create(backend.primaryText)
                    }
                }
            }
            Container {
                preferredWidth: ui.du(5.0)
                preferredHeight: ui.du(5.0)
                verticalAlignment: VerticalAlignment.Center
                layout: DockLayout {}
                gestureHandlers: [
                    TapHandler {
                        onTapped: {
                            if (backend.activeThreadPinnedId.length > 0) {
                                backend.setPinnedMessage(backend.activeThreadPinnedId, false);
                            }
                        }
                    }
                ]
                Label {
                    text: "\u00D7"
                    horizontalAlignment: HorizontalAlignment.Center
                    verticalAlignment: VerticalAlignment.Center
                    textStyle {
                        fontSize: FontSize.Medium
                        fontWeight: FontWeight.Bold
                        color: Color.create(backend.secondaryText)
                    }
                }
            }
        }

        Container {
            visible: backend.liveLocationActive
            horizontalAlignment: HorizontalAlignment.Fill
            background: Color.create(backend.surfaceBg)
            leftPadding: ui.du(1.4)
            rightPadding: ui.du(1.2)
            topPadding: ui.du(0.6)
            bottomPadding: ui.du(0.6)
            layout: StackLayout { orientation: LayoutOrientation.LeftToRight }
            ImageView {
                imageSource: "asset:///icons/ic_location.png"
                filterColor: Color.create("#F59E0B")
                loadEffect: ImageViewLoadEffect.None
                preferredWidth: ui.du(3.0)
                preferredHeight: ui.du(3.0)
                rightMargin: ui.du(0.8)
                verticalAlignment: VerticalAlignment.Center
            }
            Label {
                text: backend.liveLocationRemainingText
                verticalAlignment: VerticalAlignment.Center
                layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                textStyle {
                    fontSize: FontSize.XSmall
                    fontWeight: FontWeight.Bold
                    color: Color.create(backend.primaryText)
                }
            }
            Button {
                text: backend.i18n.stopLiveLocation
                focusPolicy: FocusPolicy.None
                onClicked: { backend.stopLiveLocation(); }
            }
        }

        Container {
            visible: backend.activeThreadDisappearingText.length > 0
            horizontalAlignment: HorizontalAlignment.Fill
            background: Color.create(backend.surfaceBg)
            leftPadding: ui.du(1.6)
            rightPadding: ui.du(1.6)
            topPadding: ui.du(0.45)
            bottomPadding: ui.du(0.45)
            Label {
                text: "\u23F1 " + backend.activeThreadDisappearingText
                textStyle {
                    fontSize: FontSize.XXSmall
                    color: Color.create(backend.secondaryText)
                }
            }
        }

        Container {
            horizontalAlignment: HorizontalAlignment.Fill
            layoutProperties: StackLayoutProperties {
                spaceQuota: 1
            }
            layout: DockLayout {
            }

        ListView {
            id: msgList
            property variant emojiStyle: chatPage.emojiStyle
            property bool bulkSelectMode: chatPage.bulkSelectMode
            property string highlightedId: backend.highlightedMessageId
            property string accentColor: backend.activeThreadAccentColor
            property variant waveColorSelf: Color.create("#FFFFFF")
            property variant waveColorActive: msgList.accentColor.length > 0 ? Color.create(msgList.accentColor) : Color.create("#0084FF")
            property variant waveColorIdle: Color.create(backend.primaryText)
            property string playingPath: chatPage.playingAudioPath
            property bool audioIsPlaying: chatPage.voiceIsPlaying
            property real audioProgress: chatPage.voiceProgress
            property string audioLiveTime: chatPage.voiceLiveTime
            property double audioSpeedVal: chatPage.audioSpeed
            property bool gifPlaybackActive: !forwardSheet.opened && !createPollSheet.opened && !pollVoteSheet.opened && !mediaPreviewSheet.opened && !locationSheet.opened && !chatPage.emojiPickerOpen
            property variant pausedGifIds: ({})
            function toggleGifPaused(msgId) {
                if (!msgId || msgId.length === 0) {
                    return;
                }
                var next = {};
                var cur = msgList.pausedGifIds || {};
                for (var k in cur) {
                    if (cur.hasOwnProperty(k) && cur[k]) {
                        next[k] = true;
                    }
                }
                if (next[msgId]) {
                    delete next[msgId];
                } else {
                    next[msgId] = true;
                }
                msgList.pausedGifIds = next;
            }
            property string pendingVideoId: chatPage.pendingVideoMsgId
            property real bubbleMaxW: Math.round(chatPage.pageWidth * 5.0 / 9.0)
            scrollRole: chatPage.emojiPickerOpen ? ScrollRole.None : ScrollRole.Main
            horizontalAlignment: HorizontalAlignment.Fill
            verticalAlignment: VerticalAlignment.Fill
            layout: StackListLayout {
                orientation: LayoutOrientation.BottomToTop
            }
            dataModel: backend.messagesModel

            function startBulkSelect(indexPath) {
                chatPage.enterBulkSelect(indexPath);
            }

            function jumpToMsg(msgId) {
                chatPage.jumpToMessage(msgId);
            }

            onSelectionChanged: {
                chatPage.updateBulkCounts();
            }

            onTouch: {
                if (event.isDown()) {
                    composer.loseFocus();
                }
            }

            onTriggered: {
                var triggeredItem = dataModel.data(indexPath);
                if (!chatPage.bulkSelectMode && triggeredItem && triggeredItem.send_failed) {
                    backend.retryFailedMessage(triggeredItem.id);
                    return;
                }
                if (!chatPage.bulkSelectMode) {
                    return;
                }
                var item = triggeredItem;
                if (item && (!item.row_type || item.row_type == "msg") && item.id && item.id.length > 0 && item.kind != "unsent") {
                    msgList.toggleSelection(indexPath);
                }
            }

            attachedObjects: [
                ListScrollStateHandler {
                    id: msgScrollHandler
                    property bool userScrolled: false
                    onScrollingChanged: {
                        if (scrolling) {
                            userScrolled = true;
                        } else if (atEnd && userScrolled && backend.hasMoreHistory && !backend.busy) {
                            backend.loadOlderMessages();
                        }
                    }
                    onAtEndChanged: {
                        if (atEnd && userScrolled && backend.hasMoreHistory && !backend.busy) {
                            backend.loadOlderMessages();
                        }
                    }
                    onAtBeginningChanged: {
                        chatPage.showScrollBottomBtn = !atBeginning;
                    }
                }
            ]

            function itemType(data, indexPath) {
                if (data && (data.row_type == "date" || data.row_type == "system" || data.row_type == "system_toggle" || data.row_type == "poll")) {
                    return data.row_type;
                }
                return "msg";
            }

            function openPollVote(pollId, question, options) {
                chatPage.openPollVoteSheet(pollId, question, options);
            }

            function expandSystemRun(runKey) {
                backend.expandSystemRun(runKey);
            }

            function openLink(url) {
                backend.openUrl(url);
            }

            function openLinkIn(url) {
                backend.openUrlIn(url);
            }

            function firstUrlInText(txt) {
                if (!txt) {
                    return "";
                }
                var m = ("" + txt).match(/https?:\/\/[^\s<>"]+/i);
                return m ? m[0] : "";
            }

            function openFile(path, name, mime) {
                backend.openFile(path, name, mime);
            }

            function isAudioAttachment(kind, mime, name, path) {
                var k = (kind || "").toLowerCase();
                var m = (mime || "").toLowerCase();
                var n = (name || path || "").toLowerCase();
                return k === "audio" || k === "voice" || m.indexOf("audio/") === 0
                    || n.indexOf(".m4a") > 0 || n.indexOf(".ogg") > 0 || n.indexOf(".mp3") > 0
                    || n.indexOf(".wav") > 0 || n.indexOf(".aac") > 0 || n.indexOf(".opus") > 0;
            }

            function playVoice(path, name) {
                chatPage.playVoiceInline(path, name);
            }

            function toggleVoiceBubble(path) {
                var raw = path ? ("" + path).trim() : "";
                if (raw.length === 0) {
                    return;
                }
                if (chatPage.playingAudioPath === raw) {
                    chatPage.toggleVoicePlayPause();
                } else {
                    chatPage.playVoiceInline(raw, backend.i18n.voiceMessage);
                }
            }

            function cycleSpeed() {
                chatPage.cycleVoiceSpeed();
            }

            function openPhoto(url) {
                chatPage.openImage(url);
            }

            function openVideo(path, name, mime) {
                chatPage.openVideoPlayer(path, name, mime);
            }

            function playVideoItem(msgId, filePath, fileMime) {
                chatPage.requestVideoPlay(msgId, filePath, fileMime);
            }

            function copyText(text) {
                backend.copyText(text);
            }

            function recordTouchY(wy) {
                if (wy && wy > 0) {
                    chatPage.lastTouchY = wy;
                }
            }

            function openReactPicker(messageId, isSelf, msgKind) {
                chatPage.openReactBar(messageId, isSelf, msgKind);
            }

            function quickReactMsg(messageId, emoji) {
                if (backend.connected && messageId && messageId.length > 0) {
                    backend.reactMessage(messageId, emoji);
                }
            }

            function showReactions(messageId) {
                chatPage.openReactionDetails(messageId);
            }

            function truncText(s, maxLen) {
                if (!s || s.length <= maxLen) {
                    return s || "";
                }
                return s.substring(0, maxLen) + "...";
            }

            function domainOfUrl(u) {
                if (!u || u.length === 0) {
                    return "";
                }
                var s = u.replace(/^https?:\/\//i, "");
                var sl = s.indexOf("/");
                if (sl >= 0) {
                    s = s.substring(0, sl);
                }
                var q = s.indexOf("?");
                if (q >= 0) {
                    s = s.substring(0, q);
                }
                if (s.indexOf("www.") === 0) {
                    s = s.substring(4);
                }
                return s;
            }

            function linkFooterText(u, title) {
                var urlStr = u ? ("" + u).replace(/^\s+|\s+$/g, "") : "";
                if (urlStr.length === 0) {
                    return "";
                }
                if (title && urlStr == ("" + title).replace(/^\s+|\s+$/g, "")) {
                    return "";
                }
                if (urlStr.length > 60) {
                    var dom = msgList.domainOfUrl(urlStr);
                    return dom.length > 0 ? dom : msgList.truncText(urlStr, 60);
                }
                return urlStr;
            }

            function replyMsg(messageId, senderName, msgText) {
                chatPage.cancelEdit();
                backend.setReplyTarget(messageId, senderName, msgText);
                composer.requestFocus();
            }

            function startEditMsg(messageId, msgText) {
                chatPage.startEdit(messageId, msgText);
            }

            function forwardMsg(messageId) {
                chatPage.openForwardSheet(messageId);
            }

            function togglePinMsg(messageId) {
                if (!messageId || messageId.length === 0) {
                    return;
                }
                backend.setPinnedMessage(messageId, backend.activeThreadPinnedId !== messageId);
            }

            function bumpMsg(messageId) {
                if (!messageId || messageId.length === 0) {
                    return;
                }
                backend.bumpMessage(messageId);
            }

            function openDeleteDialog(messageId, isSelf) {
                if (!messageId || messageId.length === 0) {
                    return;
                }
                chatPage.deleteTargetId = messageId;
                chatPage.deleteTargetIsSelf = !!isSelf && backend.connected;
                deleteMsgDialog.title = backend.i18n.deleteLabel;
                if (chatPage.deleteTargetIsSelf) {
                    deleteMsgDialog.confirmButton.label = backend.i18n.unsend;
                    deleteMsgDialog.customButton.label = backend.i18n.deleteForMe;
                } else {
                    deleteMsgDialog.confirmButton.label = backend.i18n.deleteForMe;
                    deleteMsgDialog.customButton.label = "";
                }
                deleteMsgDialog.cancelButton.label = backend.i18n.cancel;
                deleteMsgDialog.show();
            }

            function openEditOrSelect(messageId, msgText, canEdit, indexPath) {
                if (!canEdit) {
                    chatPage.enterBulkSelect(indexPath);
                    return;
                }
                chatPage.moreTargetId = messageId;
                chatPage.moreTargetText = msgText || "";
                chatPage.moreTargetIndexPath = indexPath;
                editOrSelectDialog.title = backend.i18n.edit + " / " + backend.i18n.selectItems;
                editOrSelectDialog.confirmButton.label = backend.i18n.edit;
                editOrSelectDialog.customButton.label = backend.i18n.selectItems;
                editOrSelectDialog.cancelButton.label = backend.i18n.cancel;
                editOrSelectDialog.show();
            }

            function callBack() {
                backend.startCall();
            }

            function photoDispW(w, h) {
                var maxW = Math.max(ui.du(20), msgList.bubbleMaxW - ui.du(3));
                if (!w || !h || w <= 0 || h <= 0) {
                    return Math.min(ui.du(34), maxW);
                }
                var maxH = ui.du(44);
                var scale = Math.min(maxW / w, maxH / h);
                if (scale > 1.8) {
                    scale = 1.8;
                }
                return Math.max(ui.du(12), Math.round(w * scale));
            }

            function photoDispH(w, h) {
                var maxW = Math.max(ui.du(20), msgList.bubbleMaxW - ui.du(3));
                if (!w || !h || w <= 0 || h <= 0) {
                    return Math.min(ui.du(34), maxW);
                }
                var maxH = ui.du(44);
                var scale = Math.min(maxW / w, maxH / h);
                if (scale > 1.8) {
                    scale = 1.8;
                }
                return Math.max(ui.du(12), Math.round(h * scale));
            }

            listItemComponents: [
                ListItemComponent {
                    type: "date"
                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        preferredHeight: ui.du(4.7)
                        leftPadding: ui.du(2)
                        rightPadding: ui.du(2)
                        layout: StackLayout {
                            orientation: LayoutOrientation.LeftToRight
                        }

                        Container {
                            verticalAlignment: VerticalAlignment.Center
                            preferredHeight: ui.px(1)
                            background: Color.create(backend.dividerColor)
                            layoutProperties: StackLayoutProperties {
                                spaceQuota: 1
                            }
                        }

                        Label {
                            leftMargin: ui.du(1.2)
                            rightMargin: ui.du(1.2)
                            verticalAlignment: VerticalAlignment.Center
                            text: ListItemData.date_label
                            textStyle {
                                fontSize: FontSize.XXSmall
                                fontWeight: FontWeight.Bold
                                color: Color.create(backend.secondaryText)
                            }
                        }

                        Container {
                            verticalAlignment: VerticalAlignment.Center
                            preferredHeight: ui.px(1)
                            background: Color.create(backend.dividerColor)
                            layoutProperties: StackLayoutProperties {
                                spaceQuota: 1
                            }
                        }
                    }
                },
                ListItemComponent {
                    type: "system"
                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        leftPadding: ui.du(3.0)
                        rightPadding: ui.du(3.0)
                        topPadding: ui.du(0.4)
                        bottomPadding: ui.du(0.4)
                        layout: StackLayout {
                            orientation: LayoutOrientation.LeftToRight
                        }
                        Label {
                            layoutProperties: StackLayoutProperties {
                                spaceQuota: 1
                            }
                            text: ListItemData.text || ""
                            textFormat: TextFormat.Plain
                            multiline: true
                            textStyle {
                                fontSize: FontSize.XXSmall
                                color: Color.create(backend.secondaryText)
                                textAlign: TextAlign.Center
                            }
                        }
                    }
                },
                ListItemComponent {
                    type: "system_toggle"
                    Container {
                        id: sysToggleRow
                        horizontalAlignment: HorizontalAlignment.Fill
                        leftPadding: ui.du(3.0)
                        rightPadding: ui.du(3.0)
                        topPadding: ui.du(0.35)
                        bottomPadding: ui.du(0.7)
                        layout: StackLayout {
                            orientation: LayoutOrientation.LeftToRight
                        }
                        gestureHandlers: [
                            TapHandler {
                                onTapped: {
                                    sysToggleRow.ListItem.view.expandSystemRun(ListItemData.run_key);
                                }
                            }
                        ]
                        Label {
                            layoutProperties: StackLayoutProperties {
                                spaceQuota: 1
                            }
                            text: ListItemData.label || backend.i18n.showAll
                            textFormat: TextFormat.Plain
                            textStyle {
                                fontSize: FontSize.XXSmall
                                fontWeight: FontWeight.Bold
                                color: Color.create("#2563EB")
                                textAlign: TextAlign.Center
                            }
                        }
                    }
                },
                ListItemComponent {
                    type: "poll"
                    Container {
                        id: pollRow
                        horizontalAlignment: HorizontalAlignment.Fill
                        leftPadding: ui.du(1.5)
                        rightPadding: ui.du(1.5)
                        topPadding: ui.du(0.9)
                        bottomPadding: ui.du(0.9)
                        layout: StackLayout {
                            orientation: LayoutOrientation.LeftToRight
                        }

                        Container {
                            layoutProperties: StackLayoutProperties {
                                spaceQuota: 1
                            }
                        }

                        Container {
                            preferredWidth: msgRow.ListItem.view.bubbleMaxW
                            maxWidth: msgRow.ListItem.view.bubbleMaxW
                            layout: DockLayout {
                            }

                            ImageView {
                                imageSource: "asset:///icons/msg_box.amd"
                                filterColor: Color.create(backend.incomingBubbleBg)
                                loadEffect: ImageViewLoadEffect.None
                                horizontalAlignment: HorizontalAlignment.Fill
                                verticalAlignment: VerticalAlignment.Fill
                            }

                            Container {
                                horizontalAlignment: HorizontalAlignment.Fill
                                leftPadding: ui.du(1.4)
                                rightPadding: ui.du(1.4)
                                topPadding: ui.du(1.0)
                                bottomPadding: ui.du(1.0)
                                layout: StackLayout {
                                    orientation: LayoutOrientation.TopToBottom
                                }

                                Label {
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    text: backend.i18n.pollTitle
                                    topMargin: 0
                                    bottomMargin: ui.du(0.25)
                                    textStyle {
                                        fontSize: FontSize.XXSmall
                                        fontWeight: FontWeight.Bold
                                        color: Color.create("#2563EB")
                                        textAlign: TextAlign.Center
                                    }
                                }

                                Label {
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    text: ListItemData.poll_question && ListItemData.poll_question.length > 0 ? ListItemData.poll_question : (ListItemData.text || "")
                                    textFormat: TextFormat.Plain
                                    multiline: true
                                    topMargin: 0
                                    bottomMargin: 0
                                    textStyle {
                                        base: pollRow.ListItem.view.emojiStyle
                                        fontSize: FontSize.Small
                                        fontWeight: FontWeight.Bold
                                        color: Color.create(backend.incomingText)
                                        textAlign: TextAlign.Center
                                    }
                                }

                                Label {
                                    visible: ListItemData.poll_options_summary && ListItemData.poll_options_summary.length > 0
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    text: ListItemData.poll_options_summary || ""
                                    textFormat: TextFormat.Plain
                                    multiline: true
                                    topMargin: ui.du(0.6)
                                    bottomMargin: 0
                                    textStyle {
                                        base: pollRow.ListItem.view.emojiStyle
                                        fontSize: backend.fontSizeLevel == 0 ? FontSize.Small : (backend.fontSizeLevel == 2 ? FontSize.Large : (backend.fontSizeLevel == 3 ? FontSize.XLarge : (backend.fontSizeLevel == 4 ? FontSize.XXLarge : FontSize.Medium)))
                                        color: Color.create(backend.incomingText)
                                    }
                                }

                                Container {
                                    visible: ListItemData.poll_id && ListItemData.poll_id.length > 0 && ListItemData.poll_options && ListItemData.poll_options.length > 0
                                    topPadding: ui.du(0.85)
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    Button {
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        text: backend.i18n.vote
                                        enabled: backend.connected
                                        focusPolicy: FocusPolicy.None
                                        onClicked: {
                                            pollRow.ListItem.view.openPollVote(ListItemData.poll_id, ListItemData.poll_question || "", ListItemData.poll_options);
                                        }
                                    }
                                }

                                Label {
                                    visible: ListItemData.timeLabel && ListItemData.timeLabel.length > 0
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    text: ListItemData.timeLabel || ""
                                    topMargin: ui.du(0.55)
                                    bottomMargin: 0
                                    textStyle {
                                        fontSize: FontSize.XXSmall
                                        color: Color.create(backend.secondaryText)
                                        textAlign: TextAlign.Center
                                    }
                                }
                            }
                        }

                        Container {
                            layoutProperties: StackLayoutProperties {
                                spaceQuota: 1
                            }
                        }
                    }
                },
                ListItemComponent {
                    type: "msg"
                    Container {
                        id: msgRow
                        horizontalAlignment: HorizontalAlignment.Fill
                        leftPadding: ui.du(1.4)
                        rightPadding: ui.du(1.4)
                        topPadding: ListItemData.grouped_above ? ui.du(0.2) : ui.du(0.95)
                        bottomPadding: ListItemData.grouped_below ? ui.du(0.15) : ui.du(0.4)
                        background: (msgRow.ListItem.view && ((msgRow.ListItem.view.bulkSelectMode && msgRow.ListItem.selected) || (msgRow.ListItem.view.highlightedId.length > 0 && ListItemData.id === msgRow.ListItem.view.highlightedId))) ? Color.create(backend.lightMode ? "#DBEAFE" : "#172554") : Color.Transparent
                        layout: StackLayout {
                            orientation: LayoutOrientation.LeftToRight
                        }
                        onTouchCapture: {
                            if (event.touchType == TouchType.Down) {
                                msgRow.ListItem.view.recordTouchY(event.windowY);
                            }
                        }
                        contextActions: [
                            ActionSet {
                                title: ListItemData.is_self ? backend.i18n.youWord : (ListItemData.sender_name || "")
                                subtitle: ListItemData.timeLabel || ""
                                actions: [
                                    ActionItem {
                                        title: backend.i18n.react
                                        imageSource: "asset:///icons/ic_react.png"
                                        enabled: backend.connected && ListItemData.id && ListItemData.id.length > 0 && ListItemData.kind != "unsent" && ListItemData.kind != "call"
                                        onTriggered: {
                                            msgRow.ListItem.view.openReactPicker(ListItemData.id, ListItemData.is_self, ListItemData.kind || "");
                                        }
                                    },
                                    ActionItem {
                                        title: backend.i18n.reply
                                        imageSource: "asset:///icons/ic_reply.png"
                                        enabled: backend.connected && ListItemData.id && ListItemData.id.length > 0 && ListItemData.kind != "unsent"
                                        onTriggered: {
                                            var sName = ListItemData.is_self ? backend.i18n.youWord : (ListItemData.sender_name || "");
                                            msgRow.ListItem.view.replyMsg(ListItemData.id, sName, ListItemData.text || "");
                                        }
                                    },
                                    ActionItem {
                                        title: backend.i18n.openInTitle
                                        imageSource: "asset:///icons/ic_info.png"
                                        enabled: ListItemData.kind != "unsent" && ((ListItemData.link_url && ListItemData.link_url.length > 0) || (msgRow.ListItem.view && msgRow.ListItem.view.firstUrlInText(ListItemData.text).length > 0))
                                        onTriggered: {
                                            var u = (ListItemData.link_url && ListItemData.link_url.length > 0)
                                                ? ListItemData.link_url
                                                : msgRow.ListItem.view.firstUrlInText(ListItemData.text);
                                            if (u && u.length > 0) {
                                                msgRow.ListItem.view.openLinkIn(u);
                                            }
                                        }
                                    },
                                    ActionItem {
                                        title: backend.i18n.copyText
                                        imageSource: "asset:///icons/ic_copy.png"
                                        enabled: ListItemData.kind != "unsent" && ((ListItemData.text && ListItemData.text.length > 0) || (ListItemData.link_url && ListItemData.link_url.length > 0))
                                        onTriggered: {
                                            var toCopy = (ListItemData.text && ListItemData.text.length > 0) ? ListItemData.text : (ListItemData.link_url || "");
                                            msgRow.ListItem.view.copyText(toCopy);
                                        }
                                    },
                                    ActionItem {
                                        title: backend.i18n.forward
                                        imageSource: "asset:///icons/ic_send.png"
                                        enabled: backend.connected && ListItemData.id && ListItemData.id.length > 0 && ListItemData.kind != "unsent" && ListItemData.kind != "call" && ListItemData.kind != "poll"
                                        onTriggered: {
                                            msgRow.ListItem.view.forwardMsg(ListItemData.id);
                                        }
                                    },
                                    ActionItem {
                                        title: (backend.activeThreadPinnedId === ListItemData.id) ? backend.i18n.unpinMessage : backend.i18n.pinMessage
                                        imageSource: "asset:///icons/ic_info.png"
                                        enabled: backend.connected && ListItemData.id && ListItemData.id.length > 0 && ListItemData.kind != "unsent"
                                        onTriggered: {
                                            msgRow.ListItem.view.togglePinMsg(ListItemData.id);
                                        }
                                    },
                                    ActionItem {
                                        title: backend.i18n.bumpMessage
                                        imageSource: "asset:///icons/ic_reply.png"
                                        enabled: backend.connected && backend.activeThreadEncrypted && ListItemData.id && ListItemData.id.length > 0 && ListItemData.kind != "unsent" && ListItemData.kind != "call"
                                        onTriggered: {
                                            msgRow.ListItem.view.bumpMsg(ListItemData.id);
                                        }
                                    },
                                    ActionItem {
                                        title: (backend.connected && ListItemData.is_self && ListItemData.kind != "unsent" && ListItemData.kind != "call" && ListItemData.kind != "poll" && ListItemData.text && ListItemData.text.length > 0) ? (backend.i18n.edit + " / " + backend.i18n.selectItems) : backend.i18n.selectItems
                                        imageSource: "asset:///icons/ic_compact.png"
                                        enabled: ListItemData.id && ListItemData.id.length > 0 && ListItemData.kind != "unsent"
                                        onTriggered: {
                                            var canEdit = backend.connected && ListItemData.is_self && ListItemData.kind != "call" && ListItemData.kind != "poll" && ListItemData.text && ListItemData.text.length > 0;
                                            msgRow.ListItem.view.openEditOrSelect(ListItemData.id, ListItemData.text || "", canEdit, msgRow.ListItem.indexPath);
                                        }
                                    },
                                    DeleteActionItem {
                                        title: backend.i18n.deleteLabel
                                        enabled: ListItemData.id && ListItemData.id.length > 0 && ListItemData.kind != "unsent"
                                        onTriggered: {
                                            msgRow.ListItem.view.openDeleteDialog(ListItemData.id, !!ListItemData.is_self);
                                        }
                                    }
                                ]
                            }
                        ]

                        Container {
                            visible: msgRow.ListItem.view && msgRow.ListItem.view.bulkSelectMode
                            preferredWidth: ui.du(4.2)
                            preferredHeight: ui.du(4.2)
                            rightMargin: ui.du(1.0)
                            verticalAlignment: VerticalAlignment.Center
                            layout: DockLayout {
                            }
                            ImageView {
                                imageSource: "asset:///icons/circle.png"
                                filterColor: msgRow.ListItem.selected ? Color.create("#0084FF") : Color.create(backend.dividerColor)
                                loadEffect: ImageViewLoadEffect.None
                                horizontalAlignment: HorizontalAlignment.Fill
                                verticalAlignment: VerticalAlignment.Fill
                            }
                            Label {
                                visible: msgRow.ListItem.selected
                                text: "\u2713"
                                horizontalAlignment: HorizontalAlignment.Center
                                verticalAlignment: VerticalAlignment.Center
                                textStyle {
                                    fontSize: FontSize.Small
                                    fontWeight: FontWeight.Bold
                                    color: Color.White
                                }
                            }
                        }

                        Container {
                            visible: ListItemData.is_self
                            layoutProperties: StackLayoutProperties {
                                spaceQuota: 1
                            }
                        }

                        // Native BB10 9-slice speech bubble + floating bottom-right Messenger reaction pill
                        Container {
                            layout: DockLayout {
                            }

                            Container {
                                bottomPadding: (ListItemData.reactionsText && ListItemData.reactionsText.length > 0) ? ui.du(2.5) : 0
                                rightPadding: (ListItemData.reactionsText && ListItemData.reactionsText.length > 0) ? ui.du(0.6) : 0

                        Container {
                            id: bubbleWrap
                            property bool noBubbleBg: !!ListItemData.photo_only && !(ListItemData.reply_to_id && ListItemData.reply_to_id.length > 0) && !(ListItemData.reply_to_text && ListItemData.reply_to_text.length > 0)
                            property bool hasTail: !ListItemData.grouped_below && !ListItemData.photo_only
                            maxWidth: msgRow.ListItem.view.bubbleMaxW
                            layout: DockLayout {
                            }
                            gestureHandlers: [
                                DoubleTapHandler {
                                    onDoubleTapped: {
                                        if (backend.connected && ListItemData.id && ListItemData.id.length > 0 && ListItemData.kind != "unsent" && ListItemData.kind != "call") {
                                            msgRow.ListItem.view.quickReactMsg(ListItemData.id, "\u2764\uFE0F");
                                        }
                                    }
                                }
                            ]

                            ImageView {
                                visible: !bubbleWrap.noBubbleBg && ListItemData.is_self && (!msgRow.ListItem.view || msgRow.ListItem.view.accentColor === "#0084FF")
                                imageSource: bubbleWrap.hasTail ? "asset:///icons/msg_out_tail_glow.amd" : "asset:///icons/msg_box_glow.amd"
                                loadEffect: ImageViewLoadEffect.None
                                horizontalAlignment: HorizontalAlignment.Fill
                                verticalAlignment: VerticalAlignment.Fill
                            }

                            ImageView {
                                visible: !bubbleWrap.noBubbleBg && ListItemData.is_self && msgRow.ListItem.view && msgRow.ListItem.view.accentColor !== "#0084FF"
                                imageSource: bubbleWrap.hasTail ? "asset:///icons/msg_out_tail.amd" : "asset:///icons/msg_box.amd"
                                filterColor: Color.create(msgRow.ListItem.view ? msgRow.ListItem.view.accentColor : "#0084FF")
                                loadEffect: ImageViewLoadEffect.None
                                horizontalAlignment: HorizontalAlignment.Fill
                                verticalAlignment: VerticalAlignment.Fill
                            }

                            ImageView {
                                visible: !bubbleWrap.noBubbleBg && !ListItemData.is_self
                                imageSource: bubbleWrap.hasTail ? "asset:///icons/msg_in_tail.amd" : "asset:///icons/msg_box.amd"
                                filterColor: Color.create(backend.incomingBubbleBg)
                                loadEffect: ImageViewLoadEffect.None
                                horizontalAlignment: HorizontalAlignment.Fill
                                verticalAlignment: VerticalAlignment.Fill
                            }

                            Container {
                                leftPadding: bubbleWrap.noBubbleBg ? 0 : (ListItemData.photo_only ? ui.du(0.45) : ui.du(1.35))
                                rightPadding: bubbleWrap.noBubbleBg ? 0 : (ListItemData.photo_only ? ui.du(0.45) : ui.du(1.35))
                                topPadding: bubbleWrap.noBubbleBg ? 0 : (ListItemData.photo_only ? ui.du(0.45) : ui.du(0.85))
                                bottomPadding: (bubbleWrap.noBubbleBg ? 0 : (ListItemData.photo_only ? ui.du(0.45) : (ListItemData.show_time ? ui.du(0.75) : ui.du(0.85)))) + (bubbleWrap.hasTail ? ui.px(16) : 0)
                                layout: StackLayout {
                                    orientation: LayoutOrientation.TopToBottom
                                }

                                Container {
                                    visible: !ListItemData.is_self && !backend.activeThreadCanCall && !ListItemData.grouped_above
                                    bottomPadding: ui.du(0.3)
                                    Label {
                                        text: ListItemData.sender_name
                                        topMargin: 0
                                        bottomMargin: 0
                                        textStyle {
                                            fontSize: FontSize.Small
                                            fontWeight: FontWeight.Bold
                                            color: Color.create(backend.secondaryText)
                                        }
                                    }
                                }

                                Container {
                                    visible: (ListItemData.reply_to_text && ListItemData.reply_to_text.length > 0) || (ListItemData.reply_to_id && ListItemData.reply_to_id.length > 0)
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    bottomPadding: ui.du(0.6)
                                    background: ListItemData.is_self ? Color.create("#26FFFFFF") : Color.create(backend.incomingSubCardBg)
                                    layout: StackLayout {
                                        orientation: LayoutOrientation.LeftToRight
                                    }
                                    gestureHandlers: [
                                        TapHandler {
                                            onTapped: {
                                                if (ListItemData.reply_to_id && ListItemData.reply_to_id.length > 0) {
                                                    msgRow.ListItem.view.jumpToMsg(ListItemData.reply_to_id);
                                                }
                                            }
                                        }
                                    ]
                                    Container {
                                        preferredWidth: ui.px(5)
                                        verticalAlignment: VerticalAlignment.Fill
                                        background: Color.create(ListItemData.is_self ? "#FFFFFF" : "#0084FF")
                                    }
                                    Container {
                                        layoutProperties: StackLayoutProperties {
                                            spaceQuota: 1
                                        }
                                        leftPadding: ui.du(0.9)
                                        rightPadding: ui.du(0.9)
                                        topPadding: ui.du(0.5)
                                        bottomPadding: ui.du(0.5)
                                        layout: StackLayout {
                                            orientation: LayoutOrientation.TopToBottom
                                        }
                                        Label {
                                            text: (ListItemData.reply_to_sender && ListItemData.reply_to_sender.length > 0) ? ListItemData.reply_to_sender : backend.i18n.messageWord
                                            topMargin: 0
                                            bottomMargin: ui.du(0.15)
                                            textStyle {
                                                fontSize: FontSize.XXSmall
                                                fontWeight: FontWeight.Bold
                                                color: ListItemData.is_self ? Color.White : Color.create("#0084FF")
                                            }
                                        }
                                        Label {
                                            horizontalAlignment: HorizontalAlignment.Fill
                                            text: (ListItemData.reply_to_text && ListItemData.reply_to_text.length > 0) ? ListItemData.reply_to_text : backend.i18n.messageWord
                                            textFormat: TextFormat.Plain
                                            multiline: true
                                            topMargin: 0
                                            bottomMargin: 0
                                            textStyle {
                                                base: msgRow.ListItem.view.emojiStyle
                                                fontSize: FontSize.XSmall
                                                color: ListItemData.is_self ? Color.create("#E8F3FF") : Color.create(backend.secondaryText)
                                            }
                                        }
                                    }
                                }

                                Container {
                                    visible: (ListItemData.image_url && ListItemData.image_url.length > 0) || !!ListItemData.is_video
                                    bottomPadding: ListItemData.photo_only ? 0 : ui.du(0.5)
                                    layout: DockLayout {
                                    }
                                    attachedObjects: [
                                        GifAnimator {
                                            id: gifAnim
                                            source: ListItemData.is_gif
                                                ? ((ListItemData.file_path && ListItemData.file_path.length > 0)
                                                    ? ListItemData.file_path
                                                    : (ListItemData.image_url ? ListItemData.image_url : ""))
                                                : ""
                                            active: !!ListItemData.is_gif && msgRow.ListItem.view.gifPlaybackActive && !(msgRow.ListItem.view.pausedGifIds && msgRow.ListItem.view.pausedGifIds[ListItemData.id])
                                        }
                                    ]
                                    gestureHandlers: [
                                        TapHandler {
                                            onTapped: {
                                                if (ListItemData.is_gif && gifAnim.hasAnimation) {
                                                    msgRow.ListItem.view.toggleGifPaused(ListItemData.id);
                                                } else if (ListItemData.is_video) {
                                                    msgRow.ListItem.view.playVideoItem(ListItemData.id, ListItemData.file_path, ListItemData.file_mime);
                                                } else {
                                                    msgRow.ListItem.view.openPhoto(ListItemData.image_url);
                                                }
                                            }
                                        }
                                    ]
                                    Container {
                                        visible: !!ListItemData.is_video && !gifAnim.hasAnimation && (!ListItemData.image_url || ListItemData.image_url.length === 0)
                                        preferredWidth: Math.min(ui.du(34.0), Math.max(ui.du(20.0), msgRow.ListItem.view.bubbleMaxW - ui.du(3.0)))
                                        preferredHeight: ui.du(20.0)
                                        background: Color.create("#1C1E21")
                                    }
                                    ImageView {
                                        visible: gifAnim.hasAnimation
                                        image: gifAnim.frame
                                        loadEffect: ImageViewLoadEffect.None
                                        scalingMethod: ScalingMethod.AspectFit
                                        preferredWidth: msgRow.ListItem.view.photoDispW(gifAnim.frameWidth > 0 ? gifAnim.frameWidth : ListItemData.image_w, gifAnim.frameHeight > 0 ? gifAnim.frameHeight : ListItemData.image_h)
                                        preferredHeight: msgRow.ListItem.view.photoDispH(gifAnim.frameWidth > 0 ? gifAnim.frameWidth : ListItemData.image_w, gifAnim.frameHeight > 0 ? gifAnim.frameHeight : ListItemData.image_h)
                                    }
                                    ImageView {
                                        visible: !gifAnim.hasAnimation && ListItemData.image_url && ListItemData.image_url.length > 0
                                        imageSource: ListItemData.image_url
                                        loadEffect: ImageViewLoadEffect.None
                                        scalingMethod: ScalingMethod.AspectFit
                                        preferredWidth: msgRow.ListItem.view.photoDispW(ListItemData.image_w, ListItemData.image_h)
                                        preferredHeight: msgRow.ListItem.view.photoDispH(ListItemData.image_w, ListItemData.image_h)
                                    }
                                    Container {
                                        visible: !!ListItemData.is_video && !ListItemData.is_gif
                                        preferredWidth: ui.du(8.8)
                                        preferredHeight: ui.du(8.8)
                                        horizontalAlignment: HorizontalAlignment.Center
                                        verticalAlignment: VerticalAlignment.Center
                                        layout: DockLayout {
                                        }
                                        ImageView {
                                            imageSource: "asset:///icons/circle.png"
                                            filterColor: Color.create("#AA000000")
                                            loadEffect: ImageViewLoadEffect.None
                                            horizontalAlignment: HorizontalAlignment.Fill
                                            verticalAlignment: VerticalAlignment.Fill
                                        }
                                        ActivityIndicator {
                                            running: (!!ListItemData.is_video && !ListItemData.is_gif) && (!ListItemData.file_path || ListItemData.file_path.length === 0 || (msgRow.ListItem.view.pendingVideoId === ListItemData.id))
                                            visible: running
                                            preferredWidth: ui.du(8.0)
                                            preferredHeight: ui.du(8.0)
                                            horizontalAlignment: HorizontalAlignment.Center
                                            verticalAlignment: VerticalAlignment.Center
                                        }
                                        Label {
                                            text: "\u25B6"
                                            horizontalAlignment: HorizontalAlignment.Center
                                            verticalAlignment: VerticalAlignment.Center
                                            textStyle {
                                                fontSize: (!ListItemData.file_path || ListItemData.file_path.length === 0 || (msgRow.ListItem.view.pendingVideoId === ListItemData.id)) ? FontSize.Medium : FontSize.Large
                                                fontWeight: FontWeight.Bold
                                                color: Color.White
                                            }
                                        }
                                    }
                                    Container {
                                        visible: !!ListItemData.is_gif && (!gifAnim.hasAnimation || !gifAnim.active)
                                        horizontalAlignment: HorizontalAlignment.Left
                                        verticalAlignment: VerticalAlignment.Bottom
                                        leftMargin: ui.du(0.8)
                                        bottomMargin: ui.du(0.8)
                                        leftPadding: ui.du(0.9)
                                        rightPadding: ui.du(0.9)
                                        topPadding: ui.du(0.25)
                                        bottomPadding: ui.du(0.25)
                                        background: Color.create("#B8000000")
                                        Label {
                                            text: ListItemData.is_video ? "GIF \u25B6" : "GIF"
                                            topMargin: 0
                                            bottomMargin: 0
                                            textStyle {
                                                fontSize: FontSize.XXSmall
                                                fontWeight: FontWeight.Bold
                                                color: Color.White
                                            }
                                        }
                                    }
                                }

                                Container {
                                    visible: ListItemData.kind == "call"
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    topMargin: ui.du(0.3)
                                    bottomMargin: ui.du(0.3)
                                    layout: DockLayout {
                                    }

                                    ImageView {
                                        imageSource: "asset:///icons/msg_box.amd"
                                        filterColor: ListItemData.is_self ? Color.create("#4E32CC") : Color.create(backend.incomingSubCardBg)
                                        loadEffect: ImageViewLoadEffect.None
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        verticalAlignment: VerticalAlignment.Fill
                                    }

                                    Container {
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        leftPadding: ui.du(1.2)
                                        rightPadding: ui.du(1.2)
                                        topPadding: ui.du(0.9)
                                        bottomPadding: ui.du(0.9)
                                        layout: StackLayout {
                                            orientation: LayoutOrientation.TopToBottom
                                        }

                                        Label {
                                            text: ListItemData.text && ListItemData.text.length > 0 ? ListItemData.text : (ListItemData.call_type == "video" ? backend.i18n.videoCall : backend.i18n.voiceCall)
                                            multiline: true
                                            textStyle {
                                                fontSize: FontSize.Small
                                                fontWeight: FontWeight.Bold
                                                color: ListItemData.call_missed ? Color.create("#EF4444") : Color.create(ListItemData.is_self ? "#FFFFFF" : backend.incomingText)
                                            }
                                        }

                                        Container {
                                            visible: backend.activeThreadCanCall
                                            topPadding: ui.du(0.7)
                                            horizontalAlignment: HorizontalAlignment.Fill
                                            Button {
                                                horizontalAlignment: HorizontalAlignment.Fill
                                                text: backend.i18n.callBack
                                                enabled: backend.connected && !backend.callActive && backend.activeThreadCanCall
                                                focusPolicy: FocusPolicy.None
                                                onClicked: {
                                                    msgRow.ListItem.view.callBack();
                                                }
                                            }
                                        }
                                    }
                                }

                                // Android Messenger-style Inline Voice Note Bubble Player
                                Container {
                                    visible: !!ListItemData.is_audio
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    topPadding: ui.du(0.2)
                                    bottomPadding: ui.du(0.2)
                                    layout: StackLayout {
                                        orientation: LayoutOrientation.LeftToRight
                                    }

                                    // Circular Play / Pause button
                                    Container {
                                        preferredWidth: ui.du(5.2)
                                        preferredHeight: ui.du(5.2)
                                        verticalAlignment: VerticalAlignment.Center
                                        opacity: (ListItemData.file_path && ListItemData.file_path.length > 0) ? 1.0 : 0.45
                                        layout: DockLayout {
                                        }
                                        gestureHandlers: [
                                            TapHandler {
                                                onTapped: {
                                                    if (ListItemData.file_path && ListItemData.file_path.length > 0) {
                                                        msgRow.ListItem.view.toggleVoiceBubble(ListItemData.file_path);
                                                    }
                                                }
                                            }
                                        ]

                                        ImageView {
                                            imageSource: "asset:///icons/circle.png"
                                            filterColor: ListItemData.is_self ? Color.White : Color.create(msgRow.ListItem.view ? msgRow.ListItem.view.accentColor : "#0084FF")
                                            loadEffect: ImageViewLoadEffect.None
                                            horizontalAlignment: HorizontalAlignment.Fill
                                            verticalAlignment: VerticalAlignment.Fill
                                        }

                                        Label {
                                            text: (msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path && msgRow.ListItem.view.audioIsPlaying) ? "||" : "\u25B6"
                                            topMargin: 0
                                            bottomMargin: 0
                                            horizontalAlignment: HorizontalAlignment.Center
                                            verticalAlignment: VerticalAlignment.Center
                                            textStyle {
                                                fontSize: FontSize.XSmall
                                                fontWeight: FontWeight.Bold
                                                color: ListItemData.is_self ? Color.create(msgRow.ListItem.view ? msgRow.ListItem.view.accentColor : "#0084FF") : Color.White
                                            }
                                        }
                                    }

                                    // 16-bar speech waveform with live playback progress
                                    Container {
                                        leftPadding: ui.du(1.1)
                                        rightPadding: ui.du(1.0)
                                        verticalAlignment: VerticalAlignment.Center
                                        layout: StackLayout {
                                            orientation: LayoutOrientation.LeftToRight
                                        }
                                        gestureHandlers: [
                                            TapHandler {
                                                onTapped: {
                                                    if (ListItemData.file_path && ListItemData.file_path.length > 0) {
                                                        msgRow.ListItem.view.toggleVoiceBubble(ListItemData.file_path);
                                                    }
                                                }
                                            }
                                        ]

                                        Container { preferredWidth: ui.du(0.42); preferredHeight: ui.du(1.1); rightMargin: ui.du(0.32); verticalAlignment: VerticalAlignment.Center; background: ListItemData.is_self ? msgRow.ListItem.view.waveColorSelf : ((msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path) ? msgRow.ListItem.view.waveColorActive : msgRow.ListItem.view.waveColorIdle); opacity: (msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path) ? (msgRow.ListItem.view.audioProgress >= 0.02 ? 1.0 : 0.35) : 0.85 }
                                        Container { preferredWidth: ui.du(0.42); preferredHeight: ui.du(2.0); rightMargin: ui.du(0.32); verticalAlignment: VerticalAlignment.Center; background: ListItemData.is_self ? msgRow.ListItem.view.waveColorSelf : ((msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path) ? msgRow.ListItem.view.waveColorActive : msgRow.ListItem.view.waveColorIdle); opacity: (msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path) ? (msgRow.ListItem.view.audioProgress >= 0.08 ? 1.0 : 0.35) : 0.85 }
                                        Container { preferredWidth: ui.du(0.42); preferredHeight: ui.du(2.9); rightMargin: ui.du(0.32); verticalAlignment: VerticalAlignment.Center; background: ListItemData.is_self ? msgRow.ListItem.view.waveColorSelf : ((msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path) ? msgRow.ListItem.view.waveColorActive : msgRow.ListItem.view.waveColorIdle); opacity: (msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path) ? (msgRow.ListItem.view.audioProgress >= 0.14 ? 1.0 : 0.35) : 0.85 }
                                        Container { preferredWidth: ui.du(0.42); preferredHeight: ui.du(1.6); rightMargin: ui.du(0.32); verticalAlignment: VerticalAlignment.Center; background: ListItemData.is_self ? msgRow.ListItem.view.waveColorSelf : ((msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path) ? msgRow.ListItem.view.waveColorActive : msgRow.ListItem.view.waveColorIdle); opacity: (msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path) ? (msgRow.ListItem.view.audioProgress >= 0.20 ? 1.0 : 0.35) : 0.85 }
                                        Container { preferredWidth: ui.du(0.42); preferredHeight: ui.du(2.5); rightMargin: ui.du(0.32); verticalAlignment: VerticalAlignment.Center; background: ListItemData.is_self ? msgRow.ListItem.view.waveColorSelf : ((msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path) ? msgRow.ListItem.view.waveColorActive : msgRow.ListItem.view.waveColorIdle); opacity: (msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path) ? (msgRow.ListItem.view.audioProgress >= 0.27 ? 1.0 : 0.35) : 0.85 }
                                        Container { preferredWidth: ui.du(0.42); preferredHeight: ui.du(3.3); rightMargin: ui.du(0.32); verticalAlignment: VerticalAlignment.Center; background: ListItemData.is_self ? msgRow.ListItem.view.waveColorSelf : ((msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path) ? msgRow.ListItem.view.waveColorActive : msgRow.ListItem.view.waveColorIdle); opacity: (msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path) ? (msgRow.ListItem.view.audioProgress >= 0.33 ? 1.0 : 0.35) : 0.85 }
                                        Container { preferredWidth: ui.du(0.42); preferredHeight: ui.du(2.1); rightMargin: ui.du(0.32); verticalAlignment: VerticalAlignment.Center; background: ListItemData.is_self ? msgRow.ListItem.view.waveColorSelf : ((msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path) ? msgRow.ListItem.view.waveColorActive : msgRow.ListItem.view.waveColorIdle); opacity: (msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path) ? (msgRow.ListItem.view.audioProgress >= 0.40 ? 1.0 : 0.35) : 0.85 }
                                        Container { preferredWidth: ui.du(0.42); preferredHeight: ui.du(1.4); rightMargin: ui.du(0.32); verticalAlignment: VerticalAlignment.Center; background: ListItemData.is_self ? msgRow.ListItem.view.waveColorSelf : ((msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path) ? msgRow.ListItem.view.waveColorActive : msgRow.ListItem.view.waveColorIdle); opacity: (msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path) ? (msgRow.ListItem.view.audioProgress >= 0.47 ? 1.0 : 0.35) : 0.85 }
                                        Container { preferredWidth: ui.du(0.42); preferredHeight: ui.du(2.8); rightMargin: ui.du(0.32); verticalAlignment: VerticalAlignment.Center; background: ListItemData.is_self ? msgRow.ListItem.view.waveColorSelf : ((msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path) ? msgRow.ListItem.view.waveColorActive : msgRow.ListItem.view.waveColorIdle); opacity: (msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path) ? (msgRow.ListItem.view.audioProgress >= 0.53 ? 1.0 : 0.35) : 0.85 }
                                        Container { preferredWidth: ui.du(0.42); preferredHeight: ui.du(3.2); rightMargin: ui.du(0.32); verticalAlignment: VerticalAlignment.Center; background: ListItemData.is_self ? msgRow.ListItem.view.waveColorSelf : ((msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path) ? msgRow.ListItem.view.waveColorActive : msgRow.ListItem.view.waveColorIdle); opacity: (msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path) ? (msgRow.ListItem.view.audioProgress >= 0.60 ? 1.0 : 0.35) : 0.85 }
                                        Container { preferredWidth: ui.du(0.42); preferredHeight: ui.du(1.8); rightMargin: ui.du(0.32); verticalAlignment: VerticalAlignment.Center; background: ListItemData.is_self ? msgRow.ListItem.view.waveColorSelf : ((msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path) ? msgRow.ListItem.view.waveColorActive : msgRow.ListItem.view.waveColorIdle); opacity: (msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path) ? (msgRow.ListItem.view.audioProgress >= 0.67 ? 1.0 : 0.35) : 0.85 }
                                        Container { preferredWidth: ui.du(0.42); preferredHeight: ui.du(2.6); rightMargin: ui.du(0.32); verticalAlignment: VerticalAlignment.Center; background: ListItemData.is_self ? msgRow.ListItem.view.waveColorSelf : ((msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path) ? msgRow.ListItem.view.waveColorActive : msgRow.ListItem.view.waveColorIdle); opacity: (msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path) ? (msgRow.ListItem.view.audioProgress >= 0.73 ? 1.0 : 0.35) : 0.85 }
                                        Container { preferredWidth: ui.du(0.42); preferredHeight: ui.du(1.5); rightMargin: ui.du(0.32); verticalAlignment: VerticalAlignment.Center; background: ListItemData.is_self ? msgRow.ListItem.view.waveColorSelf : ((msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path) ? msgRow.ListItem.view.waveColorActive : msgRow.ListItem.view.waveColorIdle); opacity: (msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path) ? (msgRow.ListItem.view.audioProgress >= 0.80 ? 1.0 : 0.35) : 0.85 }
                                        Container { preferredWidth: ui.du(0.42); preferredHeight: ui.du(2.9); rightMargin: ui.du(0.32); verticalAlignment: VerticalAlignment.Center; background: ListItemData.is_self ? msgRow.ListItem.view.waveColorSelf : ((msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path) ? msgRow.ListItem.view.waveColorActive : msgRow.ListItem.view.waveColorIdle); opacity: (msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path) ? (msgRow.ListItem.view.audioProgress >= 0.87 ? 1.0 : 0.35) : 0.85 }
                                        Container { preferredWidth: ui.du(0.42); preferredHeight: ui.du(2.0); rightMargin: ui.du(0.32); verticalAlignment: VerticalAlignment.Center; background: ListItemData.is_self ? msgRow.ListItem.view.waveColorSelf : ((msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path) ? msgRow.ListItem.view.waveColorActive : msgRow.ListItem.view.waveColorIdle); opacity: (msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path) ? (msgRow.ListItem.view.audioProgress >= 0.93 ? 1.0 : 0.35) : 0.85 }
                                        Container { preferredWidth: ui.du(0.42); preferredHeight: ui.du(1.2); verticalAlignment: VerticalAlignment.Center; background: ListItemData.is_self ? msgRow.ListItem.view.waveColorSelf : ((msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path) ? msgRow.ListItem.view.waveColorActive : msgRow.ListItem.view.waveColorIdle); opacity: (msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path) ? (msgRow.ListItem.view.audioProgress >= 0.98 ? 1.0 : 0.35) : 0.85 }
                                    }

                                    // Duration timer (live elapsed while playing, total duration when idle)
                                    Label {
                                        topMargin: 0
                                        bottomMargin: 0
                                        verticalAlignment: VerticalAlignment.Center
                                        text: !(ListItemData.file_path && ListItemData.file_path.length > 0)
                                            ? "..."
                                            : ((msgRow.ListItem.view && msgRow.ListItem.view.playingPath === ListItemData.file_path)
                                                ? msgRow.ListItem.view.audioLiveTime
                                                : (ListItemData.audio_duration_label || "0:01"))
                                        textStyle {
                                            fontSize: FontSize.XSmall
                                            fontWeight: FontWeight.Bold
                                            color: Color.create(ListItemData.is_self ? "#FFFFFF" : backend.incomingText)
                                        }
                                    }

                                    // Inline 1x / 1.5x / 2x speed pill when active
                                    Container {
                                        visible: !!(msgRow.ListItem.view && ListItemData.file_path && msgRow.ListItem.view.playingPath === ListItemData.file_path)
                                        leftMargin: ui.du(0.6)
                                        verticalAlignment: VerticalAlignment.Center
                                        layout: DockLayout {
                                        }
                                        gestureHandlers: [
                                            TapHandler {
                                                onTapped: {
                                                    msgRow.ListItem.view.cycleSpeed();
                                                }
                                            }
                                        ]
                                        ImageView {
                                            imageSource: "asset:///icons/react_pill.amd"
                                            filterColor: ListItemData.is_self ? Color.create("#2563EB") : Color.create(backend.incomingSubCardBg)
                                            loadEffect: ImageViewLoadEffect.None
                                            horizontalAlignment: HorizontalAlignment.Fill
                                            verticalAlignment: VerticalAlignment.Fill
                                        }
                                        Container {
                                            horizontalAlignment: HorizontalAlignment.Center
                                            verticalAlignment: VerticalAlignment.Center
                                            leftPadding: ui.du(0.7)
                                            rightPadding: ui.du(0.7)
                                            topPadding: ui.du(0.3)
                                            bottomPadding: ui.du(0.3)
                                            Label {
                                                topMargin: 0
                                                bottomMargin: 0
                                                text: (msgRow.ListItem.view ? msgRow.ListItem.view.audioSpeedVal : 1) + "x"
                                                textStyle {
                                                    fontSize: FontSize.XXSmall
                                                    fontWeight: FontWeight.Bold
                                                    color: Color.create(ListItemData.is_self ? "#FFFFFF" : backend.primaryText)
                                                }
                                            }
                                        }
                                    }
                                }

                                Container {
                                    visible: !ListItemData.is_audio && !ListItemData.is_video && (ListItemData.kind == "file" || (ListItemData.file_name && ListItemData.file_name.length > 0) || (ListItemData.file_path && ListItemData.file_path.length > 0))
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    topMargin: ui.du(0.3)
                                    bottomMargin: ui.du(0.3)
                                    layout: DockLayout {
                                    }

                                    ImageView {
                                        imageSource: "asset:///icons/msg_box.amd"
                                        filterColor: ListItemData.is_self ? Color.create("#4E32CC") : Color.create(backend.incomingSubCardBg)
                                        loadEffect: ImageViewLoadEffect.None
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        verticalAlignment: VerticalAlignment.Fill
                                    }

                                    Container {
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        leftPadding: ui.du(1.2)
                                        rightPadding: ui.du(1.2)
                                        topPadding: ui.du(0.9)
                                        bottomPadding: ui.du(0.9)
                                        layout: StackLayout {
                                            orientation: LayoutOrientation.TopToBottom
                                        }

                                        Label {
                                            text: ListItemData.file_name && ListItemData.file_name.length > 0 ? ListItemData.file_name : backend.i18n.attachmentLabel
                                            multiline: true
                                            textStyle {
                                                fontSize: FontSize.Small
                                                fontWeight: FontWeight.Bold
                                                color: Color.create(ListItemData.is_self ? "#FFFFFF" : backend.incomingText)
                                            }
                                        }

                                        Container {
                                            visible: (ListItemData.file_size_label && ListItemData.file_size_label.length > 0) || (ListItemData.file_mime && ListItemData.file_mime.length > 0)
                                            Label {
                                                text: ListItemData.file_size_label && ListItemData.file_size_label.length > 0 ? ListItemData.file_size_label : ListItemData.file_mime
                                                textStyle {
                                                    fontSize: FontSize.XXSmall
                                                    color: ListItemData.is_self ? Color.create("#D6EAFF") : Color.create(backend.secondaryText)
                                                }
                                            }
                                        }

                                        Container {
                                            topPadding: ui.du(0.7)
                                            horizontalAlignment: HorizontalAlignment.Fill
                                            Button {
                                                horizontalAlignment: HorizontalAlignment.Fill
                                                text: ListItemData.file_path && ListItemData.file_path.length > 0 ? backend.i18n.open : backend.i18n.downloading
                                                enabled: ListItemData.file_path && ListItemData.file_path.length > 0
                                                focusPolicy: FocusPolicy.None
                                                onClicked: {
                                                    if (ListItemData.is_video) {
                                                        msgRow.ListItem.view.openVideo(ListItemData.file_path, ListItemData.file_name, ListItemData.file_mime);
                                                    } else if (msgRow.ListItem.view.isAudioAttachment(ListItemData.kind, ListItemData.file_mime, ListItemData.file_name, ListItemData.file_path)) {
                                                        msgRow.ListItem.view.playVoice(ListItemData.file_path, ListItemData.file_name);
                                                    } else {
                                                        msgRow.ListItem.view.openFile(ListItemData.file_path, ListItemData.file_name, ListItemData.file_mime);
                                                    }
                                                }
                                            }
                                        }
                                    }
                                }

                                Container {
                                    visible: !ListItemData.is_audio && ListItemData.text && ListItemData.text.length > 0 && ListItemData.kind != "call" && ListItemData.kind != "poll"
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    gestureHandlers: [
                                        TapHandler {
                                            onTapped: {
                                                if (ListItemData.kind != "unsent") {
                                                    var u = (ListItemData.link_url && ListItemData.link_url.length > 0)
                                                        ? ListItemData.link_url
                                                        : msgRow.ListItem.view.firstUrlInText(ListItemData.text);
                                                    if (u && u.length > 0) {
                                                        msgRow.ListItem.view.openLink(u);
                                                    }
                                                }
                                            }
                                        }
                                    ]
                                    Label {
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        text: ListItemData.text || ""
                                        textFormat: TextFormat.Plain
                                        multiline: true
                                        topMargin: 0
                                        bottomMargin: 0
                                        textStyle {
                                            base: msgRow.ListItem.view.emojiStyle
                                            fontSize: backend.fontSizeLevel == 0 ? FontSize.Small : (backend.fontSizeLevel == 2 ? FontSize.Large : (backend.fontSizeLevel == 3 ? FontSize.XLarge : (backend.fontSizeLevel == 4 ? FontSize.XXLarge : FontSize.Medium)))
                                            color: Color.create(ListItemData.is_self ? "#FFFFFF" : backend.incomingText)
                                        }
                                    }
                                }

                                Container {
                                    visible: ListItemData.kind != "unsent" && ((ListItemData.link_title && ListItemData.link_title.length > 0) || (ListItemData.link_url && ListItemData.link_url.length > 0))
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    topMargin: ui.du(0.6)
                                    bottomMargin: ui.du(0.3)
                                    layout: DockLayout {
                                    }
                                    gestureHandlers: [
                                        TapHandler {
                                            onTapped: {
                                                var u = (ListItemData.link_url && ListItemData.link_url.length > 0)
                                                    ? ListItemData.link_url
                                                    : msgRow.ListItem.view.firstUrlInText(ListItemData.text);
                                                if (u && u.length > 0) {
                                                    msgRow.ListItem.view.openLink(u);
                                                }
                                            }
                                        }
                                    ]

                                    ImageView {
                                        imageSource: "asset:///icons/msg_box.amd"
                                        filterColor: ListItemData.is_self ? Color.create("#4E32CC") : Color.create(backend.incomingSubCardBg)
                                        loadEffect: ImageViewLoadEffect.None
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        verticalAlignment: VerticalAlignment.Fill
                                    }

                                    Container {
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        layout: StackLayout {
                                            orientation: LayoutOrientation.TopToBottom
                                        }

                                        Container {
                                            visible: ListItemData.link_image_url && ListItemData.link_image_url.length > 0
                                            horizontalAlignment: HorizontalAlignment.Fill
                                            ImageView {
                                                imageSource: ListItemData.link_image_url
                                                loadEffect: ImageViewLoadEffect.None
                                                scalingMethod: ScalingMethod.AspectFill
                                                horizontalAlignment: HorizontalAlignment.Fill
                                                preferredWidth: Math.max(ui.du(20), msgRow.ListItem.view.bubbleMaxW - ui.du(4))
                                                maxWidth: Math.max(ui.du(20), msgRow.ListItem.view.bubbleMaxW - ui.du(4))
                                                preferredHeight: ui.du(20)
                                            }
                                        }

                                        Container {
                                            horizontalAlignment: HorizontalAlignment.Fill
                                            leftPadding: ui.du(1.1)
                                            rightPadding: ui.du(1.1)
                                            topPadding: ui.du(0.9)
                                            bottomPadding: ui.du(0.9)
                                            layout: StackLayout {
                                                orientation: LayoutOrientation.TopToBottom
                                            }

                                            Container {
                                                visible: ListItemData.link_title && ListItemData.link_title.length > 0
                                                Label {
                                                    text: msgRow.ListItem.view.truncText(ListItemData.link_title, 110)
                                                    multiline: true
                                                    textStyle {
                                                        fontSize: FontSize.Small
                                                        fontWeight: FontWeight.Bold
                                                        color: Color.create(ListItemData.is_self ? "#FFFFFF" : backend.incomingText)
                                                    }
                                                }
                                            }

                                            Container {
                                                visible: ListItemData.link_desc && ListItemData.link_desc.length > 0
                                                topMargin: ui.du(0.35)
                                                Label {
                                                    text: msgRow.ListItem.view.truncText(ListItemData.link_desc, 140)
                                                    multiline: true
                                                    textStyle {
                                                        fontSize: FontSize.XSmall
                                                        color: ListItemData.is_self ? Color.create("#D6EAFF") : Color.create(backend.secondaryText)
                                                    }
                                                }
                                            }

                                            Container {
                                                visible: msgRow.ListItem.view.linkFooterText(ListItemData.link_url, ListItemData.link_title).length > 0
                                                topMargin: ui.du(0.45)
                                                Label {
                                                    text: msgRow.ListItem.view.linkFooterText(ListItemData.link_url, ListItemData.link_title)
                                                    multiline: true
                                                    textStyle {
                                                        fontSize: FontSize.XXSmall
                                                        color: ListItemData.is_self ? Color.create("#E5F2FF") : Color.create(backend.incomingLinkColor)
                                                    }
                                                }
                                            }
                                        }
                                    }
                                }

                                Container {
                                    visible: ListItemData.show_time || ListItemData.send_failed
                                    horizontalAlignment: HorizontalAlignment.Right
                                    topPadding: ui.du(0.3)
                                    Label {
                                        text: ListItemData.timeLabel + ((ListItemData.is_self && !ListItemData.send_failed && ListItemData.receipt_status && ListItemData.receipt_status.length > 0) ? (" · " + ListItemData.receipt_status) : "")
                                        textStyle {
                                            fontSize: FontSize.XXSmall
                                            color: ListItemData.send_failed ? Color.create("#FCA5A5") : ((ListItemData.is_self && !bubbleWrap.noBubbleBg) ? Color.create("#D6EAFF") : Color.create(backend.secondaryText))
                                        }
                                    }
                                }
                            }
                        }
                            }

                            // Floating bottom-right crisp PNG reaction badge
                            Container {
                                visible: ListItemData.reactionsText && ListItemData.reactionsText.length > 0
                                horizontalAlignment: HorizontalAlignment.Right
                                verticalAlignment: VerticalAlignment.Bottom
                                layout: DockLayout {
                                }
                                gestureHandlers: [
                                    TapHandler {
                                        onTapped: {
                                            if (ListItemData.id && ListItemData.id.length > 0) {
                                                msgRow.ListItem.view.showReactions(ListItemData.id);
                                            }
                                        }
                                    }
                                ]

                                // Outer 2px cutout border matching chat canvas
                                ImageView {
                                    imageSource: "asset:///icons/react_pill.amd"
                                    filterColor: Color.create(backend.pageBg)
                                    loadEffect: ImageViewLoadEffect.None
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    verticalAlignment: VerticalAlignment.Fill
                                }

                                Container {
                                    topPadding: ui.px(2)
                                    bottomPadding: ui.px(2)
                                    leftPadding: ui.px(2)
                                    rightPadding: ui.px(2)
                                    layout: DockLayout {
                                    }

                                    ImageView {
                                        imageSource: "asset:///icons/react_pill.amd"
                                        filterColor: Color.create(backend.lightMode ? "#F0F2F5" : "#25272D")
                                        loadEffect: ImageViewLoadEffect.None
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        verticalAlignment: VerticalAlignment.Fill
                                    }

                                    Container {
                                        horizontalAlignment: HorizontalAlignment.Center
                                        verticalAlignment: VerticalAlignment.Center
                                        leftPadding: ui.du(0.75)
                                        rightPadding: ui.du(0.75)
                                        topPadding: ui.du(0.45)
                                        bottomPadding: ui.du(0.45)
                                        layout: StackLayout {
                                            orientation: LayoutOrientation.LeftToRight
                                        }

                                        ImageView {
                                            visible: ListItemData.react_img_1 && ListItemData.react_img_1.length > 0
                                            imageSource: (ListItemData.react_img_1 && ListItemData.react_img_1.length > 0) ? ListItemData.react_img_1 : ""
                                            preferredWidth: ui.du(3.7)
                                            preferredHeight: ui.du(3.7)
                                            scalingMethod: ScalingMethod.AspectFit
                                            loadEffect: ImageViewLoadEffect.None
                                            verticalAlignment: VerticalAlignment.Center
                                        }

                                        ImageView {
                                            visible: ListItemData.react_img_2 && ListItemData.react_img_2.length > 0
                                            leftMargin: ui.du(0.25)
                                            imageSource: (ListItemData.react_img_2 && ListItemData.react_img_2.length > 0) ? ListItemData.react_img_2 : ""
                                            preferredWidth: ui.du(3.7)
                                            preferredHeight: ui.du(3.7)
                                            scalingMethod: ScalingMethod.AspectFit
                                            loadEffect: ImageViewLoadEffect.None
                                            verticalAlignment: VerticalAlignment.Center
                                        }

                                        ImageView {
                                            visible: ListItemData.react_img_3 && ListItemData.react_img_3.length > 0
                                            leftMargin: ui.du(0.25)
                                            imageSource: (ListItemData.react_img_3 && ListItemData.react_img_3.length > 0) ? ListItemData.react_img_3 : ""
                                            preferredWidth: ui.du(3.7)
                                            preferredHeight: ui.du(3.7)
                                            scalingMethod: ScalingMethod.AspectFit
                                            loadEffect: ImageViewLoadEffect.None
                                            verticalAlignment: VerticalAlignment.Center
                                        }

                                        Label {
                                            visible: ListItemData.react_fallback && ListItemData.react_fallback.length > 0
                                            leftMargin: (ListItemData.react_img_1 && ListItemData.react_img_1.length > 0) ? ui.du(0.25) : 0
                                            topMargin: 0
                                            bottomMargin: 0
                                            verticalAlignment: VerticalAlignment.Center
                                            text: ListItemData.react_fallback || ""
                                            textFormat: TextFormat.Plain
                                            textStyle {
                                                base: msgRow.ListItem.view.emojiStyle
                                                fontSize: FontSize.Small
                                                color: Color.create(backend.primaryText)
                                            }
                                        }

                                        Label {
                                            visible: ListItemData.react_count && ListItemData.react_count > 1
                                            leftMargin: ui.du(0.4)
                                            topMargin: 0
                                            bottomMargin: 0
                                            verticalAlignment: VerticalAlignment.Center
                                            text: "" + (ListItemData.react_count || "")
                                            textStyle {
                                                fontSize: FontSize.XSmall
                                                fontWeight: FontWeight.Bold
                                                color: Color.create(backend.secondaryText)
                                            }
                                        }
                                    }
                                }
                            }
                        }

                        Container {
                            visible: !ListItemData.is_self
                            layoutProperties: StackLayoutProperties {
                                spaceQuota: 1
                            }
                        }
                    }
                }
            ]
        }

            // Floating Scroll-to-Bottom button docked inside msgList viewport (above composer & Quick Emoji)
            Container {
                visible: chatPage.showScrollBottomBtn && !chatPage.emojiPickerOpen && !chatPage.attachMenuOpen && !chatPage.bulkSelectMode
                horizontalAlignment: HorizontalAlignment.Right
                verticalAlignment: VerticalAlignment.Bottom
                rightPadding: ui.du(1.8)
                bottomPadding: ui.du(1.4)

                Container {
                    preferredWidth: ui.du(6.0)
                    preferredHeight: ui.du(6.0)
                    layout: DockLayout {
                    }
                    gestureHandlers: [
                        TapHandler {
                            onTapped: {
                                msgList.scrollToPosition(ScrollPosition.Beginning, ScrollAnimation.Smooth);
                            }
                        }
                    ]
                    ImageView {
                        imageSource: "asset:///icons/circle.png"
                        filterColor: Color.create(backend.surfaceBg)
                        loadEffect: ImageViewLoadEffect.None
                        horizontalAlignment: HorizontalAlignment.Fill
                        verticalAlignment: VerticalAlignment.Fill
                    }
                    Label {
                        text: "\u2193"
                        topMargin: 0
                        bottomMargin: 0
                        horizontalAlignment: HorizontalAlignment.Center
                        verticalAlignment: VerticalAlignment.Center
                        textStyle {
                            fontSize: FontSize.Medium
                            fontWeight: FontWeight.Bold
                            color: Color.create("#0084FF")
                        }
                    }
                }
            }

            // Live growing preview while press-and-holding Quick Reaction (Small -> Medium -> Large)
            Container {
                visible: chatPage.quickLikeHolding && chatPage.quickLikeLevel > 0
                horizontalAlignment: HorizontalAlignment.Right
                verticalAlignment: VerticalAlignment.Bottom
                rightPadding: ui.du(1.4)
                bottomPadding: ui.du(1.4)
                layout: DockLayout {}
                ImageView {
                    visible: !backend.activeThreadHasCustomEmoji
                    imageSource: "asset:///icons/btn_like_default.png"
                    loadEffect: ImageViewLoadEffect.None
                    scalingMethod: ScalingMethod.AspectFit
                    preferredWidth: chatPage.quickLikeLevel >= 3 ? ui.du(13.8) : (chatPage.quickLikeLevel === 2 ? ui.du(10.0) : ui.du(6.8))
                    preferredHeight: chatPage.quickLikeLevel >= 3 ? ui.du(13.8) : (chatPage.quickLikeLevel === 2 ? ui.du(10.0) : ui.du(6.8))
                }
                ImageView {
                    visible: backend.activeThreadHasCustomEmoji && backend.emojiAssetUrl(backend.activeThreadCustomEmoji).length > 0
                    imageSource: backend.emojiAssetUrl(backend.activeThreadCustomEmoji)
                    loadEffect: ImageViewLoadEffect.None
                    scalingMethod: ScalingMethod.AspectFit
                    preferredWidth: chatPage.quickLikeLevel >= 3 ? ui.du(12.6) : (chatPage.quickLikeLevel === 2 ? ui.du(9.0) : ui.du(6.0))
                    preferredHeight: chatPage.quickLikeLevel >= 3 ? ui.du(12.6) : (chatPage.quickLikeLevel === 2 ? ui.du(9.0) : ui.du(6.0))
                }
                Label {
                    visible: backend.activeThreadHasCustomEmoji && backend.emojiAssetUrl(backend.activeThreadCustomEmoji).length === 0
                    text: backend.activeThreadCustomEmoji
                    textStyle {
                        base: chatPage.emojiStyle
                        fontSize: chatPage.quickLikeLevel >= 3 ? FontSize.XXLarge : (chatPage.quickLikeLevel === 2 ? FontSize.XLarge : FontSize.Large)
                        color: Color.create(backend.primaryText)
                    }
                }
            }
        }

        Container {
            visible: backend.activeThreadEncrypted && !backend.e2eeConnected
            horizontalAlignment: HorizontalAlignment.Fill
            background: Color.create(backend.lightMode ? "#FEF3C7" : "#3A2A00")
            leftPadding: ui.du(1.8)
            rightPadding: ui.du(1.8)
            topPadding: ui.du(1.0)
            bottomPadding: ui.du(1.0)

            Label {
                text: "E2EE: " + (
                    backend.e2eeStatus === "reconnecting" ? backend.i18n.e2eeReconnecting
                    : (backend.e2eeStatus === "registering" || backend.e2eeStatus === "re-registering") ? backend.i18n.e2eeRegistering
                    : (backend.e2eeStatus === "disconnected" || backend.e2eeStatus.indexOf("error") === 0) ? backend.i18n.e2eeDisconnected
                    : backend.i18n.e2eeConnecting
                )
                multiline: true
                textStyle {
                    fontSize: FontSize.XSmall
                    color: Color.create(backend.lightMode ? "#92400E" : "#FFD60A")
                }
            }
        }

        Container {
            visible: backend.activeThreadEncrypted && backend.e2eeConnected && !backend.historyEnrolled
            horizontalAlignment: HorizontalAlignment.Fill
            background: Color.create(backend.surfaceBg)
            leftPadding: ui.du(1.8)
            rightPadding: ui.du(1.8)
            topPadding: ui.du(0.9)
            bottomPadding: ui.du(0.9)

            Button {
                horizontalAlignment: HorizontalAlignment.Fill
                text: backend.i18n.enterPinBanner
                onClicked: {
                    chatPage.openPin();
                }
            }
        }

        Container {
            visible: backend.chatError.length > 0
            horizontalAlignment: HorizontalAlignment.Fill
            background: Color.create(backend.lightMode ? "#FEE2E2" : "#3D1515")
            leftPadding: ui.du(1.8)
            rightPadding: ui.du(1.8)
            topPadding: ui.du(1.0)
            bottomPadding: ui.du(1.0)

            Label {
                text: backend.chatError
                multiline: true
                textStyle {
                    fontSize: FontSize.XSmall
                    color: Color.create(backend.lightMode ? "#B91C1C" : "#FF9E9E")
                }
            }
        }

        Container {
            visible: chatPage.editTargetId.length > 0
            horizontalAlignment: HorizontalAlignment.Fill
            background: Color.create(backend.surfaceBg)
            leftPadding: ui.du(1.6)
            rightPadding: ui.du(1.4)
            topPadding: ui.du(0.8)
            bottomPadding: ui.du(0.8)
            layout: StackLayout {
                orientation: LayoutOrientation.LeftToRight
            }

            Container {
                layoutProperties: StackLayoutProperties {
                    spaceQuota: 1
                }
                layout: StackLayout {
                    orientation: LayoutOrientation.TopToBottom
                }
                Label {
                    text: backend.i18n.editingMessage
                    textStyle {
                        fontSize: FontSize.XXSmall
                        fontWeight: FontWeight.Bold
                        color: Color.create("#0084FF")
                    }
                }
                Label {
                    text: chatPage.editTargetText
                    textFormat: TextFormat.Plain
                    textStyle {
                        base: chatPage.emojiStyle
                        fontSize: FontSize.XSmall
                        color: Color.create(backend.secondaryText)
                    }
                }
            }

            Container {
                verticalAlignment: VerticalAlignment.Center
                leftPadding: ui.du(1.0)
                Button {
                    text: backend.i18n.cancel
                    focusPolicy: FocusPolicy.None
                    onClicked: {
                        chatPage.cancelEdit();
                        chatPage.clearComposer();
                    }
                }
            }
        }

        Container {
            visible: backend.replyToId.length > 0 && chatPage.editTargetId.length == 0
            horizontalAlignment: HorizontalAlignment.Fill
            background: Color.create(backend.surfaceBg)
            leftPadding: ui.du(1.6)
            rightPadding: ui.du(1.4)
            topPadding: ui.du(0.8)
            bottomPadding: ui.du(0.8)
            layout: StackLayout {
                orientation: LayoutOrientation.LeftToRight
            }

            Container {
                layoutProperties: StackLayoutProperties {
                    spaceQuota: 1
                }
                layout: StackLayout {
                    orientation: LayoutOrientation.TopToBottom
                }
                Label {
                    text: backend.i18n.replyingToPrefix + (backend.replyToSender.length > 0 ? backend.replyToSender : backend.i18n.messageWord)
                    textStyle {
                        fontSize: FontSize.XXSmall
                        fontWeight: FontWeight.Bold
                        color: Color.create("#0084FF")
                    }
                }
                Label {
                    text: backend.replyToText
                    textFormat: TextFormat.Plain
                    textStyle {
                        base: chatPage.emojiStyle
                        fontSize: FontSize.XSmall
                        color: Color.create(backend.secondaryText)
                    }
                }
            }

            Container {
                verticalAlignment: VerticalAlignment.Center
                leftPadding: ui.du(1.0)
                Button {
                    text: backend.i18n.cancel
                    focusPolicy: FocusPolicy.None
                    onClicked: {
                        backend.clearReplyTarget();
                    }
                }
            }
        }

        Container {
            horizontalAlignment: HorizontalAlignment.Fill
            preferredHeight: backend.lightMode ? ui.px(2) : ui.px(1)
            background: Color.create(backend.dividerColor)
        }

        Container {
            visible: backend.voiceRecording
            horizontalAlignment: HorizontalAlignment.Fill
            background: Color.create(backend.composerBarBg)
            leftPadding: ui.du(1.6)
            rightPadding: ui.du(1.4)
            topPadding: ui.du(1.0)
            bottomPadding: ui.du(1.0)
            layout: StackLayout {
                orientation: LayoutOrientation.LeftToRight
            }

            ImageView {
                imageSource: "asset:///icons/circle.png"
                filterColor: Color.create("#EF4444")
                loadEffect: ImageViewLoadEffect.None
                preferredWidth: ui.du(1.8)
                preferredHeight: ui.du(1.8)
                verticalAlignment: VerticalAlignment.Center
            }

            Label {
                leftMargin: ui.du(1.0)
                text: backend.i18n.recordingPrefix + backend.voiceDurationText
                verticalAlignment: VerticalAlignment.Center
                layoutProperties: StackLayoutProperties {
                    spaceQuota: 1
                }
                textStyle {
                    fontSize: FontSize.Medium
                    fontWeight: FontWeight.Bold
                    color: Color.create(backend.primaryText)
                }
            }

            Container {
                rightMargin: ui.du(0.8)
                verticalAlignment: VerticalAlignment.Center
                leftPadding: ui.du(1.4)
                rightPadding: ui.du(1.4)
                topPadding: ui.du(1.1)
                bottomPadding: ui.du(1.1)
                background: Color.create(backend.surfaceBg)
                gestureHandlers: [
                    TapHandler {
                        onTapped: {
                            backend.cancelVoiceRecord();
                        }
                    }
                ]
                Label {
                    text: backend.i18n.cancel
                    verticalAlignment: VerticalAlignment.Center
                    textStyle {
                        fontSize: FontSize.Small
                        fontWeight: FontWeight.Bold
                        color: Color.create(backend.secondaryText)
                    }
                }
            }

            Container {
                rightMargin: ui.du(0.8)
                verticalAlignment: VerticalAlignment.Center
                leftPadding: ui.du(1.4)
                rightPadding: ui.du(1.4)
                topPadding: ui.du(1.1)
                bottomPadding: ui.du(1.1)
                background: Color.create(backend.surfaceBg)
                gestureHandlers: [
                    TapHandler {
                        onTapped: {
                            backend.stopVoiceForPreview();
                        }
                    }
                ]
                Label {
                    text: backend.i18n.previewVoice
                    verticalAlignment: VerticalAlignment.Center
                    textStyle {
                        fontSize: FontSize.Small
                        fontWeight: FontWeight.Bold
                        color: Color.create(backend.primaryText)
                    }
                }
            }

            Container {
                verticalAlignment: VerticalAlignment.Center
                leftPadding: ui.du(1.8)
                rightPadding: ui.du(1.8)
                topPadding: ui.du(1.1)
                bottomPadding: ui.du(1.1)
                background: Color.create("#0084FF")
                gestureHandlers: [
                    TapHandler {
                        onTapped: {
                            backend.stopAndSendVoice();
                        }
                    }
                ]
                Label {
                    text: backend.i18n.send
                    verticalAlignment: VerticalAlignment.Center
                    textStyle {
                        fontSize: FontSize.Small
                        fontWeight: FontWeight.Bold
                        color: Color.White
                    }
                }
            }
        }

        Container {
            visible: !backend.voiceRecording && backend.voicePreviewReady
            horizontalAlignment: HorizontalAlignment.Fill
            background: Color.create(backend.composerBarBg)
            leftPadding: ui.du(1.4)
            rightPadding: ui.du(1.4)
            topPadding: ui.du(0.9)
            bottomPadding: ui.du(0.9)
            layout: StackLayout { orientation: LayoutOrientation.LeftToRight }
            Container {
                rightMargin: ui.du(0.8)
                verticalAlignment: VerticalAlignment.Center
                leftPadding: ui.du(1.4)
                rightPadding: ui.du(1.4)
                topPadding: ui.du(1.1)
                bottomPadding: ui.du(1.1)
                background: Color.create(backend.surfaceBg)
                gestureHandlers: [
                    TapHandler {
                        onTapped: {
                            chatPage.stopVoiceInline();
                            backend.cancelVoiceRecord();
                        }
                    }
                ]
                Label {
                    text: backend.i18n.discard
                    verticalAlignment: VerticalAlignment.Center
                    textStyle {
                        fontSize: FontSize.Small
                        fontWeight: FontWeight.Bold
                        color: Color.create("#EF4444")
                    }
                }
            }
            Container {
                rightMargin: ui.du(0.8)
                verticalAlignment: VerticalAlignment.Center
                leftPadding: ui.du(1.4)
                rightPadding: ui.du(1.4)
                topPadding: ui.du(1.1)
                bottomPadding: ui.du(1.1)
                background: Color.create(backend.surfaceBg)
                gestureHandlers: [
                    TapHandler {
                        onTapped: {
                            chatPage.toggleVoicePreview();
                        }
                    }
                ]
                Label {
                    text: (chatPage.playingAudioPath === backend.voicePreviewPath && voicePlayer.mediaState == MediaState.Started) ? "||" : ("\u25B6 " + backend.i18n.previewVoice)
                    verticalAlignment: VerticalAlignment.Center
                    textStyle {
                        fontSize: FontSize.Small
                        fontWeight: FontWeight.Bold
                        color: Color.create(backend.primaryText)
                    }
                }
            }
            Label {
                text: backend.voiceDurationText
                verticalAlignment: VerticalAlignment.Center
                horizontalAlignment: HorizontalAlignment.Center
                layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                textStyle {
                    fontSize: FontSize.Small
                    fontWeight: FontWeight.Bold
                    color: Color.create(backend.primaryText)
                }
            }
            Container {
                verticalAlignment: VerticalAlignment.Center
                leftPadding: ui.du(1.8)
                rightPadding: ui.du(1.8)
                topPadding: ui.du(1.1)
                bottomPadding: ui.du(1.1)
                background: Color.create("#0084FF")
                gestureHandlers: [
                    TapHandler {
                        onTapped: {
                            chatPage.stopVoiceInline();
                            backend.sendRecordedVoice();
                        }
                    }
                ]
                Label {
                    text: backend.i18n.send
                    verticalAlignment: VerticalAlignment.Center
                    textStyle {
                        fontSize: FontSize.Small
                        fontWeight: FontWeight.Bold
                        color: Color.White
                    }
                }
            }
        }

        Container {
            visible: backend.activeThreadIsRequest
            horizontalAlignment: HorizontalAlignment.Fill
            background: Color.create(backend.surfaceBg)
            leftPadding: ui.du(1.4)
            rightPadding: ui.du(1.4)
            topPadding: ui.du(0.8)
            bottomPadding: ui.du(0.8)
            layout: StackLayout {
                orientation: LayoutOrientation.LeftToRight
            }
            Label {
                verticalAlignment: VerticalAlignment.Center
                layoutProperties: StackLayoutProperties {
                    spaceQuota: 1
                }
                text: backend.i18n.messageRequests
                textStyle {
                    fontSize: FontSize.Small
                    fontWeight: FontWeight.Bold
                    color: Color.create(backend.primaryText)
                }
            }
            Button {
                rightMargin: ui.du(0.8)
                text: backend.i18n.deleteLabel
                focusPolicy: FocusPolicy.None
                onClicked: {
                    backend.deleteThread(backend.activeThreadId);
                    chatPage.backRequested();
                }
            }
            Button {
                text: backend.i18n.acceptRequest
                appearance: ControlAppearance.Primary
                focusPolicy: FocusPolicy.None
                onClicked: {
                    backend.acceptMessageRequest(backend.activeThreadId);
                }
            }
        }

        Container {
            visible: chatPage.mentionOpen
            horizontalAlignment: HorizontalAlignment.Fill
            background: Color.create(backend.surfaceBg)
            preferredHeight: ui.du(14.0)
            ListView {
                id: mentionList
                horizontalAlignment: HorizontalAlignment.Fill
                verticalAlignment: VerticalAlignment.Fill
                dataModel: mentionModel
                onTriggered: {
                    var item = mentionModel.data(indexPath);
                    if (item && item.name) {
                        chatPage.applyMention(item);
                    }
                }
                listItemComponents: [
                    ListItemComponent {
                        type: ""
                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            leftPadding: ui.du(1.6)
                            rightPadding: ui.du(1.6)
                            topPadding: ui.du(0.8)
                            bottomPadding: ui.du(0.8)
                            Label {
                                text: "@" + (ListItemData.name || "")
                                textFormat: TextFormat.Plain
                                textStyle {
                                    fontSize: FontSize.Small
                                    fontWeight: FontWeight.Bold
                                    color: Color.create(backend.primaryText)
                                }
                            }
                        }
                    }
                ]
            }
        }

        Container {
            visible: chatPage.playingAudioPath.length > 0
            horizontalAlignment: HorizontalAlignment.Fill
            background: Color.create(backend.surfaceBg)
            leftPadding: ui.du(1.4)
            rightPadding: ui.du(1.2)
            topPadding: ui.du(0.7)
            bottomPadding: ui.du(0.7)
            layout: StackLayout {
                orientation: LayoutOrientation.LeftToRight
            }
            Button {
                preferredWidth: ui.du(7.2)
                verticalAlignment: VerticalAlignment.Center
                text: voicePlayer.mediaState == MediaState.Started ? "||" : "\u25B6"
                focusPolicy: FocusPolicy.None
                onClicked: {
                    chatPage.toggleVoicePlayPause();
                }
            }
            Container {
                leftPadding: ui.du(1.0)
                rightPadding: ui.du(0.8)
                verticalAlignment: VerticalAlignment.Center
                layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                Label {
                    text: chatPage.playingAudioTitle
                    multiline: false
                    topMargin: 0
                    bottomMargin: 0
                    textStyle {
                        fontSize: FontSize.XSmall
                        fontWeight: FontWeight.Bold
                        color: Color.create(backend.primaryText)
                    }
                }
                Label {
                    text: chatPage.formatVoiceMs(voicePlayer.position) + " / " + chatPage.formatVoiceMs(voicePlayer.duration)
                    topMargin: 0
                    bottomMargin: 0
                    textStyle {
                        fontSize: FontSize.XXSmall
                        color: Color.create(backend.secondaryText)
                    }
                }
                Slider {
                    id: voiceSeekSlider
                    horizontalAlignment: HorizontalAlignment.Fill
                    topMargin: ui.du(0.2)
                    bottomMargin: 0
                    fromValue: 0
                    toValue: voicePlayer.duration > 0 ? voicePlayer.duration : 1
                    enabled: voicePlayer.duration > 0 && voicePlayer.seekable
                    onTouch: {
                        if (event.touchType == TouchType.Down) {
                            chatPage.voiceSeeking = true;
                        } else if (event.touchType == TouchType.Up || event.touchType == TouchType.Cancel) {
                            chatPage.voiceSeeking = false;
                            voicePlayer.seekTime(Math.round(voiceSeekSlider.immediateValue));
                        }
                    }
                }
            }
            Button {
                preferredWidth: ui.du(7.6)
                verticalAlignment: VerticalAlignment.Center
                rightMargin: ui.du(0.6)
                text: chatPage.audioSpeed + "x"
                focusPolicy: FocusPolicy.None
                onClicked: {
                    chatPage.cycleVoiceSpeed();
                }
            }
            Container {
                preferredWidth: ui.du(5.0)
                preferredHeight: ui.du(5.0)
                verticalAlignment: VerticalAlignment.Center
                layout: DockLayout {}
                gestureHandlers: [
                    TapHandler {
                        onTapped: {
                            chatPage.stopVoiceInline();
                        }
                    }
                ]
                Label {
                    text: "\u00D7"
                    horizontalAlignment: HorizontalAlignment.Center
                    verticalAlignment: VerticalAlignment.Center
                    textStyle {
                        fontSize: FontSize.Medium
                        fontWeight: FontWeight.Bold
                        color: Color.create(backend.secondaryText)
                    }
                }
            }
        }

        Container {
            visible: !backend.voiceRecording && !backend.voicePreviewReady && !chatPage.bulkSelectMode
            horizontalAlignment: HorizontalAlignment.Fill
            background: Color.create(backend.composerBarBg)
            leftPadding: ui.du(1.1)
            rightPadding: ui.du(1.1)
            topPadding: ui.du(0.9)
            bottomPadding: ui.du(0.9)
            layout: StackLayout {
                orientation: LayoutOrientation.LeftToRight
            }

            Container {
                rightMargin: ui.du(0.8)
                preferredWidth: ui.du(6.4)
                preferredHeight: ui.du(6.4)
                verticalAlignment: VerticalAlignment.Center
                opacity: (backend.connected && !backend.busy) ? 1.0 : 0.4
                focusPolicy: FocusPolicy.None
                layout: DockLayout {
                }
                gestureHandlers: [
                    TapHandler {
                        onTapped: {
                            if (backend.connected && !backend.busy) {
                                chatPage.closeReactBar();
                                chatPage.emojiPickerOpen = false;
                                chatPage.attachMenuOpen = !chatPage.attachMenuOpen;
                            }
                        }
                    }
                ]
                ImageView {
                    imageSource: "asset:///icons/circle.png"
                    filterColor: Color.create(chatPage.attachMenuOpen ? backend.surfaceBg : "#0084FF")
                    loadEffect: ImageViewLoadEffect.None
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                }
                Label {
                    text: chatPage.attachMenuOpen ? "\u00D7" : "+"
                    horizontalAlignment: HorizontalAlignment.Center
                    verticalAlignment: VerticalAlignment.Center
                    textStyle {
                        fontSize: FontSize.Large
                        fontWeight: FontWeight.Bold
                        color: Color.create(chatPage.attachMenuOpen ? backend.primaryText : "#FFFFFF")
                    }
                }
            }

            Container {
                rightMargin: ui.du(0.8)
                preferredWidth: ui.du(6.4)
                preferredHeight: ui.du(6.4)
                verticalAlignment: VerticalAlignment.Center
                opacity: !backend.busy ? 1.0 : 0.4
                focusPolicy: FocusPolicy.None
                layout: DockLayout {
                }
                gestureHandlers: [
                    TapHandler {
                        onTapped: {
                            if (!backend.busy) {
                                chatPage.closeReactBar();
                                chatPage.attachMenuOpen = false;
                                chatPage.emojiPickerOpen = !chatPage.emojiPickerOpen;
                            }
                        }
                    }
                ]
                ImageView {
                    imageSource: "asset:///icons/circle.png"
                    filterColor: Color.create(chatPage.emojiPickerOpen ? "#0084FF" : (backend.lightMode ? "#E5E7EB" : "#2E3035"))
                    loadEffect: ImageViewLoadEffect.None
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                }
                ImageView {
                    imageSource: "asset:///icons/ic_react.png"
                    filterColor: Color.create(chatPage.emojiPickerOpen ? "#FFFFFF" : backend.secondaryText)
                    loadEffect: ImageViewLoadEffect.None
                    preferredWidth: ui.du(3.8)
                    preferredHeight: ui.du(3.8)
                    horizontalAlignment: HorizontalAlignment.Center
                    verticalAlignment: VerticalAlignment.Center
                }
            }

            Container {
                layoutProperties: StackLayoutProperties {
                    spaceQuota: 1
                }
                verticalAlignment: VerticalAlignment.Center
                layout: DockLayout {
                }

                ImageView {
                    imageSource: "asset:///icons/bubble.amd"
                    filterColor: Color.create(backend.composerPillBg)
                    loadEffect: ImageViewLoadEffect.None
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                }

                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Center
                    leftPadding: ui.du(1.2)
                    rightPadding: ui.du(1.0)
                    topPadding: ui.du(0.2)
                    bottomPadding: ui.du(0.2)

                    TextField {
                        id: composer
                        hintText: backend.i18n.messageHint
                        inputMode: TextFieldInputMode.Chat
                        minHeight: ui.du(6.2)
                        backgroundVisible: false
                        focusHighlightEnabled: false
                        focusRetentionPolicyFlags: FocusRetentionPolicy.LoseToFocusable
                        textStyle.base: chatPage.emojiStyle
                        textStyle.color: Color.create(backend.primaryText)
                        onTextChanging: {
                            chatPage.draftText = text;
                            var nonEmpty = text.trim().length > 0;
                            chatPage.hasDraftText = nonEmpty;
                            backend.notifyTyping(nonEmpty);
                            if (chatPage.boundThreadId.length > 0 && chatPage.editTargetId.length === 0) {
                                backend.saveDraft(chatPage.boundThreadId, text);
                            }
                            chatPage.updateMentionSuggestions(text);
                        }
                        input {
                            submitKey: SubmitKey.Send
                            submitKeyFocusBehavior: SubmitKeyFocusBehavior.Keep
                            onSubmitted: {
                                chatPage.submitText();
                            }
                        }
                    }
                }
            }

            Container {
                visible: chatPage.hasDraftText
                leftPadding: ui.du(0.7)
                verticalAlignment: VerticalAlignment.Center
                ImageButton {
                    defaultImageSource: "asset:///icons/btn_send_default.png"
                    pressedImageSource: "asset:///icons/btn_send_pressed.png"
                    disabledImageSource: "asset:///icons/btn_send_disabled.png"
                    preferredWidth: ui.du(6.6)
                    preferredHeight: ui.du(6.6)
                    enabled: backend.connected
                    focusPolicy: FocusPolicy.None
                    onClicked: {
                        chatPage.submitText();
                    }
                }
            }

            Container {
                visible: !chatPage.hasDraftText
                leftPadding: ui.du(0.7)
                verticalAlignment: VerticalAlignment.Center
                opacity: backend.connected ? 1.0 : 0.4
                Container {
                    preferredWidth: ui.du(6.6)
                    preferredHeight: ui.du(6.6)
                    layout: DockLayout {
                    }
                    attachedObjects: [
                        QTimer {
                            id: quickLikeTimer
                            interval: 420
                            singleShot: false
                            onTimeout: {
                                if (!chatPage.quickLikeHolding) {
                                    quickLikeTimer.stop();
                                    return;
                                }
                                if (chatPage.quickLikeLevel < 3) {
                                    chatPage.quickLikeLevel = chatPage.quickLikeLevel + 1;
                                } else {
                                    quickLikeTimer.stop();
                                }
                            }
                        }
                    ]
                    onTouch: {
                        if (event.isDown()) {
                            if (backend.connected) {
                                chatPage.quickLikeHolding = true;
                                chatPage.quickLikeLevel = 1;
                                quickLikeTimer.start();
                            }
                        } else if (event.isUp()) {
                            if (chatPage.quickLikeHolding) {
                                quickLikeTimer.stop();
                                var sz = chatPage.quickLikeLevel;
                                chatPage.quickLikeHolding = false;
                                chatPage.quickLikeLevel = 0;
                                chatPage.sendQuickLike(sz);
                            }
                        } else if (event.isCancel()) {
                            quickLikeTimer.stop();
                            chatPage.quickLikeHolding = false;
                            chatPage.quickLikeLevel = 0;
                        }
                    }
                    ImageView {
                        visible: !backend.activeThreadHasCustomEmoji
                        imageSource: "asset:///icons/btn_like_default.png"
                        loadEffect: ImageViewLoadEffect.None
                        preferredWidth: ui.du(6.6)
                        preferredHeight: ui.du(6.6)
                        horizontalAlignment: HorizontalAlignment.Center
                        verticalAlignment: VerticalAlignment.Center
                    }
                    ImageView {
                        visible: backend.activeThreadHasCustomEmoji && backend.emojiAssetUrl(backend.activeThreadCustomEmoji).length > 0
                        imageSource: backend.emojiAssetUrl(backend.activeThreadCustomEmoji)
                        loadEffect: ImageViewLoadEffect.None
                        preferredWidth: ui.du(4.4)
                        preferredHeight: ui.du(4.4)
                        horizontalAlignment: HorizontalAlignment.Center
                        verticalAlignment: VerticalAlignment.Center
                    }
                    Label {
                        visible: backend.activeThreadHasCustomEmoji && backend.emojiAssetUrl(backend.activeThreadCustomEmoji).length == 0
                        text: backend.activeThreadCustomEmoji
                        horizontalAlignment: HorizontalAlignment.Center
                        verticalAlignment: VerticalAlignment.Center
                        textStyle {
                            base: chatPage.emojiStyle
                            fontSize: FontSize.Large
                            color: Color.create(backend.primaryText)
                        }
                    }
                }
            }
        }

        Container {
            visible: chatPage.bulkSelectMode
            horizontalAlignment: HorizontalAlignment.Fill
            background: Color.create(backend.composerBarBg)
            leftPadding: ui.du(1.2)
            rightPadding: ui.du(1.2)
            topPadding: ui.du(0.9)
            bottomPadding: ui.du(0.9)
            layout: StackLayout {
                orientation: LayoutOrientation.LeftToRight
            }
            Label {
                verticalAlignment: VerticalAlignment.Center
                rightMargin: ui.du(0.8)
                text: chatPage.bulkSelectedCount + ""
                textStyle {
                    fontSize: FontSize.Medium
                    fontWeight: FontWeight.Bold
                    color: Color.create("#0084FF")
                }
            }
            Button {
                rightMargin: ui.du(0.6)
                layoutProperties: StackLayoutProperties {
                    spaceQuota: 1
                }
                text: backend.i18n.copyText
                enabled: chatPage.bulkSelectedCount > 0
                focusPolicy: FocusPolicy.None
                onClicked: {
                    chatPage.bulkCopySelected();
                }
            }
            Button {
                rightMargin: ui.du(0.6)
                layoutProperties: StackLayoutProperties {
                    spaceQuota: 1
                }
                text: backend.i18n.forward
                enabled: backend.connected && chatPage.bulkSelectedCount > 0
                focusPolicy: FocusPolicy.None
                onClicked: {
                    chatPage.bulkForwardSelected();
                }
            }
            Button {
                rightMargin: ui.du(0.6)
                layoutProperties: StackLayoutProperties {
                    spaceQuota: 1
                }
                text: backend.i18n.unsend
                enabled: backend.connected && chatPage.bulkSelfSelectedCount > 0
                focusPolicy: FocusPolicy.None
                onClicked: {
                    chatPage.bulkUnsendSelected();
                }
            }
            Button {
                text: "\u00D7"
                preferredWidth: ui.du(7.2)
                focusPolicy: FocusPolicy.None
                onClicked: {
                    chatPage.exitBulkSelect();
                }
            }
        }

        Container {
            visible: chatPage.attachMenuOpen && !backend.voiceRecording && !backend.voicePreviewReady
            horizontalAlignment: HorizontalAlignment.Fill
            preferredHeight: backend.lightMode ? ui.px(2) : ui.px(1)
            background: Color.create(backend.dividerColor)
        }

        // Messenger-style bottom attachment tray (+ menu)
        Container {
            visible: chatPage.attachMenuOpen && !backend.voiceRecording && !backend.voicePreviewReady
            horizontalAlignment: HorizontalAlignment.Fill
            background: Color.create(backend.composerBarBg)
            leftPadding: ui.du(1.0)
            rightPadding: ui.du(1.0)
            topPadding: ui.du(1.1)
            bottomPadding: ui.du(1.3)
            layout: StackLayout {
                orientation: LayoutOrientation.LeftToRight
            }

            // 1. Camera
            Container {
                layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                gestureHandlers: [
                    TapHandler {
                        onTapped: {
                            chatPage.attachMenuOpen = false;
                            backend.captureCameraPhoto();
                        }
                    }
                ]
                Container {
                    horizontalAlignment: HorizontalAlignment.Center
                    preferredWidth: ui.du(8.2)
                    preferredHeight: ui.du(8.2)
                    layout: DockLayout {}
                    ImageView {
                        imageSource: "asset:///icons/circle.png"
                        filterColor: Color.create("#0084FF")
                        loadEffect: ImageViewLoadEffect.None
                        horizontalAlignment: HorizontalAlignment.Fill
                        verticalAlignment: VerticalAlignment.Fill
                    }
                    ImageView {
                        imageSource: "asset:///icons/ic_camera.png"
                        filterColor: Color.create("#FFFFFF")
                        loadEffect: ImageViewLoadEffect.None
                        preferredWidth: ui.du(4.6)
                        preferredHeight: ui.du(4.6)
                        horizontalAlignment: HorizontalAlignment.Center
                        verticalAlignment: VerticalAlignment.Center
                    }
                }
                Label {
                    horizontalAlignment: HorizontalAlignment.Center
                    topMargin: ui.du(0.5)
                    text: backend.i18n.attachCamera
                    textStyle {
                        fontSize: FontSize.XXSmall
                        color: Color.create(backend.secondaryText)
                    }
                }
            }

            // 2. Image / Photo & Video
            Container {
                layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                gestureHandlers: [
                    TapHandler {
                        onTapped: {
                            chatPage.attachMenuOpen = false;
                            imagePicker.open();
                        }
                    }
                ]
                Container {
                    horizontalAlignment: HorizontalAlignment.Center
                    preferredWidth: ui.du(8.2)
                    preferredHeight: ui.du(8.2)
                    layout: DockLayout {}
                    ImageView {
                        imageSource: "asset:///icons/circle.png"
                        filterColor: Color.create("#22C55E")
                        loadEffect: ImageViewLoadEffect.None
                        horizontalAlignment: HorizontalAlignment.Fill
                        verticalAlignment: VerticalAlignment.Fill
                    }
                    ImageView {
                        imageSource: "asset:///icons/ic_image.png"
                        filterColor: Color.create("#FFFFFF")
                        loadEffect: ImageViewLoadEffect.None
                        preferredWidth: ui.du(4.6)
                        preferredHeight: ui.du(4.6)
                        horizontalAlignment: HorizontalAlignment.Center
                        verticalAlignment: VerticalAlignment.Center
                    }
                }
                Label {
                    horizontalAlignment: HorizontalAlignment.Center
                    topMargin: ui.du(0.5)
                    text: backend.i18n.attachImage
                    textStyle {
                        fontSize: FontSize.XXSmall
                        color: Color.create(backend.secondaryText)
                    }
                }
            }

            // 3. Voice Recording
            Container {
                layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                gestureHandlers: [
                    TapHandler {
                        onTapped: {
                            chatPage.attachMenuOpen = false;
                            backend.startVoiceRecord();
                        }
                    }
                ]
                Container {
                    horizontalAlignment: HorizontalAlignment.Center
                    preferredWidth: ui.du(8.2)
                    preferredHeight: ui.du(8.2)
                    layout: DockLayout {}
                    ImageView {
                        imageSource: "asset:///icons/circle.png"
                        filterColor: Color.create("#EF4444")
                        loadEffect: ImageViewLoadEffect.None
                        horizontalAlignment: HorizontalAlignment.Fill
                        verticalAlignment: VerticalAlignment.Fill
                    }
                    ImageView {
                        imageSource: "asset:///icons/ic_unmute.png"
                        filterColor: Color.create("#FFFFFF")
                        loadEffect: ImageViewLoadEffect.None
                        preferredWidth: ui.du(4.6)
                        preferredHeight: ui.du(4.6)
                        horizontalAlignment: HorizontalAlignment.Center
                        verticalAlignment: VerticalAlignment.Center
                    }
                }
                Label {
                    horizontalAlignment: HorizontalAlignment.Center
                    topMargin: ui.du(0.5)
                    text: backend.i18n.attachVoice
                    textStyle {
                        fontSize: FontSize.XXSmall
                        color: Color.create(backend.secondaryText)
                    }
                }
            }

            // 4. Files
            Container {
                layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                gestureHandlers: [
                    TapHandler {
                        onTapped: {
                            chatPage.attachMenuOpen = false;
                            mediaPicker.open();
                        }
                    }
                ]
                Container {
                    horizontalAlignment: HorizontalAlignment.Center
                    preferredWidth: ui.du(8.2)
                    preferredHeight: ui.du(8.2)
                    layout: DockLayout {}
                    ImageView {
                        imageSource: "asset:///icons/circle.png"
                        filterColor: Color.create("#A855F7")
                        loadEffect: ImageViewLoadEffect.None
                        horizontalAlignment: HorizontalAlignment.Fill
                        verticalAlignment: VerticalAlignment.Fill
                    }
                    ImageView {
                        imageSource: "asset:///icons/ic_attach.png"
                        filterColor: Color.create("#FFFFFF")
                        loadEffect: ImageViewLoadEffect.None
                        preferredWidth: ui.du(4.6)
                        preferredHeight: ui.du(4.6)
                        horizontalAlignment: HorizontalAlignment.Center
                        verticalAlignment: VerticalAlignment.Center
                    }
                }
                Label {
                    horizontalAlignment: HorizontalAlignment.Center
                    topMargin: ui.du(0.5)
                    text: backend.i18n.attachFile
                    textStyle {
                        fontSize: FontSize.XXSmall
                        color: Color.create(backend.secondaryText)
                    }
                }
            }

            // 5. Location
            Container {
                layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                gestureHandlers: [
                    TapHandler {
                        onTapped: {
                            chatPage.attachMenuOpen = false;
                            locationSheet.open();
                        }
                    }
                ]
                Container {
                    horizontalAlignment: HorizontalAlignment.Center
                    preferredWidth: ui.du(8.2)
                    preferredHeight: ui.du(8.2)
                    layout: DockLayout {}
                    ImageView {
                        imageSource: "asset:///icons/circle.png"
                        filterColor: Color.create("#F59E0B")
                        loadEffect: ImageViewLoadEffect.None
                        horizontalAlignment: HorizontalAlignment.Fill
                        verticalAlignment: VerticalAlignment.Fill
                    }
                    ImageView {
                        imageSource: "asset:///icons/ic_location.png"
                        filterColor: Color.create("#FFFFFF")
                        loadEffect: ImageViewLoadEffect.None
                        preferredWidth: ui.du(4.6)
                        preferredHeight: ui.du(4.6)
                        horizontalAlignment: HorizontalAlignment.Center
                        verticalAlignment: VerticalAlignment.Center
                    }
                }
                Label {
                    horizontalAlignment: HorizontalAlignment.Center
                    topMargin: ui.du(0.5)
                    text: backend.i18n.attachLocation
                    textStyle {
                        fontSize: FontSize.XXSmall
                        color: Color.create(backend.secondaryText)
                    }
                }
            }

            // 6. Poll
            Container {
                layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                gestureHandlers: [
                    TapHandler {
                        onTapped: {
                            chatPage.attachMenuOpen = false;
                            pollQuestionField.text = "";
                            pollOpt1Field.text = "";
                            pollOpt2Field.text = "";
                            pollOpt3Field.text = "";
                            pollOpt4Field.text = "";
                            createPollSheet.open();
                        }
                    }
                ]
                Container {
                    horizontalAlignment: HorizontalAlignment.Center
                    preferredWidth: ui.du(8.2)
                    preferredHeight: ui.du(8.2)
                    layout: DockLayout {}
                    ImageView {
                        imageSource: "asset:///icons/circle.png"
                        filterColor: Color.create("#10B981")
                        loadEffect: ImageViewLoadEffect.None
                        horizontalAlignment: HorizontalAlignment.Fill
                        verticalAlignment: VerticalAlignment.Fill
                    }
                    ImageView {
                        imageSource: "asset:///icons/ic_info.png"
                        filterColor: Color.create("#FFFFFF")
                        loadEffect: ImageViewLoadEffect.None
                        preferredWidth: ui.du(4.6)
                        preferredHeight: ui.du(4.6)
                        horizontalAlignment: HorizontalAlignment.Center
                        verticalAlignment: VerticalAlignment.Center
                    }
                }
                Label {
                    horizontalAlignment: HorizontalAlignment.Center
                    topMargin: ui.du(0.5)
                    text: backend.i18n.attachPoll
                    textStyle {
                        fontSize: FontSize.XXSmall
                        color: Color.create(backend.secondaryText)
                    }
                }
            }
        }

        Container {
            visible: chatPage.emojiPickerOpen && !backend.voiceRecording && !backend.voicePreviewReady
            horizontalAlignment: HorizontalAlignment.Fill
            preferredHeight: backend.lightMode ? ui.px(2) : ui.px(1)
            background: Color.create(backend.dividerColor)
        }

        EmojiPicker {
            id: emojiPicker
            visible: chatPage.emojiPickerOpen && !backend.voiceRecording && !backend.voicePreviewReady
            onPicked: {
                composer.text = composer.text + emoji;
                chatPage.draftText = composer.text;
                chatPage.hasDraftText = composer.text.trim().length > 0;
            }
            onGifPicked: {
                chatPage.emojiPickerOpen = false;
                backend.sendGif(gifUrl);
            }
            onBackspaceRequested: {
                var t = composer.text;
                if (t && t.length > 0) {
                    var cut = 1;
                    var last = t.charCodeAt(t.length - 1);
                    if (last >= 0xDC00 && last <= 0xDFFF && t.length >= 2) {
                        var prev = t.charCodeAt(t.length - 2);
                        if (prev >= 0xD800 && prev <= 0xDBFF) {
                            cut = 2;
                        }
                    }
                    composer.text = t.substring(0, t.length - cut);
                    chatPage.draftText = composer.text;
                    chatPage.hasDraftText = composer.text.trim().length > 0;
                }
            }
        }
        }

        // Floating Quick-Reaction Popup + Full Emote Menu
        Container {
            visible: chatPage.reactTargetId.length > 0
            horizontalAlignment: HorizontalAlignment.Fill
            verticalAlignment: VerticalAlignment.Fill
            layout: DockLayout {
            }

            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                verticalAlignment: VerticalAlignment.Fill
                background: Color.create("#44000000")
                gestureHandlers: [
                    TapHandler {
                        onTapped: {
                            chatPage.closeReactBar();
                        }
                    }
                ]
            }

            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                verticalAlignment: VerticalAlignment.Top
                topPadding: chatPage.reactPopupTop
                leftPadding: ui.du(2.0)
                rightPadding: ui.du(2.0)
                layout: StackLayout {
                    orientation: LayoutOrientation.TopToBottom
                }

                // Card 1: Compact Quick 5 emotes + "+" button
                Container {
                    visible: !chatPage.reactExpanded
                    horizontalAlignment: chatPage.reactTargetIsSelf ? HorizontalAlignment.Right : HorizontalAlignment.Left
                    layout: DockLayout {
                    }

                    ImageView {
                        imageSource: "asset:///icons/bubble.amd"
                        filterColor: Color.create(backend.lightMode ? "#FFFFFF" : "#242526")
                        loadEffect: ImageViewLoadEffect.None
                        horizontalAlignment: HorizontalAlignment.Fill
                        verticalAlignment: VerticalAlignment.Fill
                    }

                    Container {
                        leftPadding: ui.du(1.0)
                        rightPadding: ui.du(1.0)
                        topPadding: ui.du(0.6)
                        bottomPadding: ui.du(0.6)
                        layout: StackLayout {
                            orientation: LayoutOrientation.LeftToRight
                        }

                        ReactEmojiBtn { emojiStyle: chatPage.emojiStyle; emoji: "\u2764\uFE0F"; onPicked: chatPage.pickReaction(emoji); }
                        ReactEmojiBtn { emojiStyle: chatPage.emojiStyle; emoji: "\uD83D\uDE02"; onPicked: chatPage.pickReaction(emoji); }
                        ReactEmojiBtn { emojiStyle: chatPage.emojiStyle; emoji: "\uD83D\uDE2E"; onPicked: chatPage.pickReaction(emoji); }
                        ReactEmojiBtn { emojiStyle: chatPage.emojiStyle; emoji: "\uD83D\uDE22"; onPicked: chatPage.pickReaction(emoji); }
                        ReactEmojiBtn { emojiStyle: chatPage.emojiStyle; emoji: "\uD83D\uDC4D"; onPicked: chatPage.pickReaction(emoji); }

                        Container {
                            leftMargin: ui.du(0.4)
                            preferredWidth: ui.du(6.6)
                            preferredHeight: ui.du(6.6)
                            verticalAlignment: VerticalAlignment.Center
                            layout: DockLayout {
                            }
                            gestureHandlers: [
                                TapHandler {
                                    onTapped: {
                                        chatPage.reactExpanded = true;
                                        chatPage.updateReactPopupTop();
                                    }
                                }
                            ]
                            ImageView {
                                imageSource: "asset:///icons/circle.png"
                                filterColor: Color.create(backend.lightMode ? "#E5E7EB" : "#3A3B3C")
                                loadEffect: ImageViewLoadEffect.None
                                horizontalAlignment: HorizontalAlignment.Fill
                                verticalAlignment: VerticalAlignment.Fill
                            }
                            Label {
                                text: "+"
                                horizontalAlignment: HorizontalAlignment.Center
                                verticalAlignment: VerticalAlignment.Center
                                textStyle {
                                    fontSize: FontSize.Large
                                    fontWeight: FontWeight.Bold
                                    color: Color.create(backend.primaryText)
                                }
                            }
                        }
                    }
                }

                // Card 2: Expanded emote menu (24 emotes)
                Container {
                    visible: chatPage.reactExpanded
                    horizontalAlignment: HorizontalAlignment.Center
                    preferredWidth: ui.du(47.0)
                    layout: DockLayout {
                    }

                    ImageView {
                        imageSource: "asset:///icons/bubble.amd"
                        filterColor: Color.create(backend.lightMode ? "#FFFFFF" : "#242526")
                        loadEffect: ImageViewLoadEffect.None
                        horizontalAlignment: HorizontalAlignment.Fill
                        verticalAlignment: VerticalAlignment.Fill
                    }

                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        leftPadding: ui.du(1.2)
                        rightPadding: ui.du(1.2)
                        topPadding: ui.du(0.9)
                        bottomPadding: ui.du(0.9)
                        layout: StackLayout {
                            orientation: LayoutOrientation.TopToBottom
                        }

                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            bottomPadding: ui.du(0.5)
                            layout: StackLayout {
                                orientation: LayoutOrientation.LeftToRight
                            }
                            Label {
                                text: backend.i18n.chooseReaction
                                verticalAlignment: VerticalAlignment.Center
                                layoutProperties: StackLayoutProperties {
                                    spaceQuota: 1
                                }
                                textStyle {
                                    fontSize: FontSize.Small
                                    fontWeight: FontWeight.Bold
                                    color: Color.create(backend.secondaryText)
                                }
                            }
                            Container {
                                preferredWidth: ui.du(5.6)
                                preferredHeight: ui.du(5.6)
                                layout: DockLayout {
                                }
                                gestureHandlers: [
                                    TapHandler {
                                        onTapped: {
                                            chatPage.closeReactBar();
                                        }
                                    }
                                ]
                                Label {
                                    text: "\u00D7"
                                    horizontalAlignment: HorizontalAlignment.Center
                                    verticalAlignment: VerticalAlignment.Center
                                    textStyle {
                                        fontSize: FontSize.Large
                                        fontWeight: FontWeight.Bold
                                        color: Color.create(backend.secondaryText)
                                    }
                                }
                            }
                        }

                        Container {
                            layout: StackLayout { orientation: LayoutOrientation.LeftToRight }
                            ReactEmojiBtn { emojiStyle: chatPage.emojiStyle; emoji: "\u2764\uFE0F"; onPicked: chatPage.pickReaction(emoji); }
                            ReactEmojiBtn { emojiStyle: chatPage.emojiStyle; emoji: "\uD83D\uDE02"; onPicked: chatPage.pickReaction(emoji); }
                            ReactEmojiBtn { emojiStyle: chatPage.emojiStyle; emoji: "\uD83D\uDE2E"; onPicked: chatPage.pickReaction(emoji); }
                            ReactEmojiBtn { emojiStyle: chatPage.emojiStyle; emoji: "\uD83D\uDE22"; onPicked: chatPage.pickReaction(emoji); }
                            ReactEmojiBtn { emojiStyle: chatPage.emojiStyle; emoji: "\uD83D\uDE21"; onPicked: chatPage.pickReaction(emoji); }
                            ReactEmojiBtn { emojiStyle: chatPage.emojiStyle; emoji: "\uD83D\uDC4D"; onPicked: chatPage.pickReaction(emoji); }
                        }
                        Container {
                            layout: StackLayout { orientation: LayoutOrientation.LeftToRight }
                            ReactEmojiBtn { emojiStyle: chatPage.emojiStyle; emoji: "\uD83D\uDC4E"; onPicked: chatPage.pickReaction(emoji); }
                            ReactEmojiBtn { emojiStyle: chatPage.emojiStyle; emoji: "\uD83D\uDD25"; onPicked: chatPage.pickReaction(emoji); }
                            ReactEmojiBtn { emojiStyle: chatPage.emojiStyle; emoji: "\uD83C\uDF89"; onPicked: chatPage.pickReaction(emoji); }
                            ReactEmojiBtn { emojiStyle: chatPage.emojiStyle; emoji: "\uD83D\uDC4F"; onPicked: chatPage.pickReaction(emoji); }
                            ReactEmojiBtn { emojiStyle: chatPage.emojiStyle; emoji: "\uD83D\uDE4F"; onPicked: chatPage.pickReaction(emoji); }
                            ReactEmojiBtn { emojiStyle: chatPage.emojiStyle; emoji: "\uD83D\uDE0D"; onPicked: chatPage.pickReaction(emoji); }
                        }
                        Container {
                            layout: StackLayout { orientation: LayoutOrientation.LeftToRight }
                            ReactEmojiBtn { emojiStyle: chatPage.emojiStyle; emoji: "\uD83E\uDD70"; onPicked: chatPage.pickReaction(emoji); }
                            ReactEmojiBtn { emojiStyle: chatPage.emojiStyle; emoji: "\uD83D\uDE18"; onPicked: chatPage.pickReaction(emoji); }
                            ReactEmojiBtn { emojiStyle: chatPage.emojiStyle; emoji: "\uD83E\uDD14"; onPicked: chatPage.pickReaction(emoji); }
                            ReactEmojiBtn { emojiStyle: chatPage.emojiStyle; emoji: "\uD83D\uDE0E"; onPicked: chatPage.pickReaction(emoji); }
                            ReactEmojiBtn { emojiStyle: chatPage.emojiStyle; emoji: "\uD83D\uDE2D"; onPicked: chatPage.pickReaction(emoji); }
                            ReactEmojiBtn { emojiStyle: chatPage.emojiStyle; emoji: "\uD83E\uDD2F"; onPicked: chatPage.pickReaction(emoji); }
                        }
                        Container {
                            layout: StackLayout { orientation: LayoutOrientation.LeftToRight }
                            ReactEmojiBtn { emojiStyle: chatPage.emojiStyle; emoji: "\uD83D\uDCAF"; onPicked: chatPage.pickReaction(emoji); }
                            ReactEmojiBtn { emojiStyle: chatPage.emojiStyle; emoji: "\uD83D\uDC4C"; onPicked: chatPage.pickReaction(emoji); }
                            ReactEmojiBtn { emojiStyle: chatPage.emojiStyle; emoji: "\uD83E\uDD73"; onPicked: chatPage.pickReaction(emoji); }
                            ReactEmojiBtn { emojiStyle: chatPage.emojiStyle; emoji: "\uD83E\uDD23"; onPicked: chatPage.pickReaction(emoji); }
                            ReactEmojiBtn { emojiStyle: chatPage.emojiStyle; emoji: "\uD83D\uDE34"; onPicked: chatPage.pickReaction(emoji); }
                            ReactEmojiBtn { emojiStyle: chatPage.emojiStyle; emoji: "\uD83D\uDC80"; onPicked: chatPage.pickReaction(emoji); }
                        }
                    }
                }
            }
        }
    }

    attachedObjects: [
        ComponentDefinition {
            id: pinSheetDef
            source: "PinSheet.qml"
        },
        ComponentDefinition {
            id: threadInfoSheetDef
            source: "ThreadInfoSheet.qml"
        },
        ComponentDefinition {
            id: imageViewerDef
            source: "ImageViewerSheet.qml"
        },
        ComponentDefinition {
            id: videoPlayerDef
            source: "VideoPlayerSheet.qml"
        },
        MediaPlayer {
            id: voicePlayer
            onMediaStateChanged: {
                chatPage.voiceIsPlaying = (mediaState == MediaState.Started);
                if (mediaState == MediaState.Started && chatPage.audioSpeed !== 1.0 && typeof voicePlayer.setSpeed === "function") {
                    voicePlayer.setSpeed(chatPage.audioSpeed);
                }
            }
            onError: {
                console.log("voicePlayer error: " + mediaError + " pos=" + position);
                chatPage.stopVoiceInline();
            }
            onPositionChanged: {
                chatPage.voiceLiveTime = chatPage.formatVoiceMs(position);
                chatPage.voiceProgress = (duration > 0) ? Math.min(1.0, Math.max(0.0, position / duration)) : 0.0;
                if (!chatPage.voiceSeeking) {
                    voiceSeekSlider.value = position;
                }
            }
            onPlaybackCompleted: {
                var nxt = backend.nextAudioMessage(chatPage.playingAudioPath);
                if (nxt && nxt.file_path && nxt.file_path.length > 0) {
                    chatPage.playVoiceInline(nxt.file_path, backend.i18n.voiceMessage);
                } else {
                    chatPage.stopVoiceInline();
                }
            }
        },
        FilePicker {
            id: imagePicker
            type: FileType.Picture | FileType.Video
            defaultType: FileType.Picture
            mode: FilePickerMode.PickerMultiple
            title: backend.i18n.pickMediaTitle
            onFileSelected: {
                var cap = (chatPage.draftText.length > 0 ? chatPage.draftText : composer.text).trim();
                if (selectedFiles.length === 1) {
                    var lp = ("" + selectedFiles[0]).toLowerCase();
                    if (lp.indexOf(".jpg") > 0 || lp.indexOf(".jpeg") > 0 || lp.indexOf(".png") > 0 || lp.indexOf(".webp") > 0 || lp.indexOf(".bmp") > 0) {
                        backend.openMediaPreview(selectedFiles[0]);
                        mediaPreviewCaption.text = cap;
                        mediaPreviewSheet.open();
                        return;
                    }
                    backend.sendMedia(selectedFiles[0]);
                } else if (selectedFiles.length > 1) {
                    backend.sendMediaBatch(selectedFiles);
                }
                if (selectedFiles.length > 0 && cap.length > 0) {
                    backend.sendMessage(cap);
                    chatPage.clearComposer();
                }
            }
        },
        ArrayDataModel {
            id: reactionDetailsModel
        },
        SystemDialog {
            id: deleteMsgDialog
            title: backend.i18n.deleteLabel
            cancelButton.label: backend.i18n.cancel
            onFinished: {
                if (chatPage.deleteTargetId.length === 0) {
                    return;
                }
                if (deleteMsgDialog.result == SystemUiResult.ConfirmButtonSelection) {
                    if (chatPage.deleteTargetIsSelf) {
                        backend.unsendMessage(chatPage.deleteTargetId);
                    } else {
                        backend.deleteMessageForMe(chatPage.deleteTargetId);
                    }
                } else if (deleteMsgDialog.result == SystemUiResult.CustomButtonSelection && chatPage.deleteTargetIsSelf) {
                    backend.deleteMessageForMe(chatPage.deleteTargetId);
                }
                chatPage.deleteTargetId = "";
            }
        },
        SystemDialog {
            id: editOrSelectDialog
            cancelButton.label: backend.i18n.cancel
            onFinished: {
                if (editOrSelectDialog.result == SystemUiResult.ConfirmButtonSelection) {
                    if (chatPage.moreTargetId.length > 0) {
                        chatPage.startEdit(chatPage.moreTargetId, chatPage.moreTargetText);
                    }
                } else if (editOrSelectDialog.result == SystemUiResult.CustomButtonSelection) {
                    chatPage.enterBulkSelect(chatPage.moreTargetIndexPath);
                }
                chatPage.moreTargetId = "";
            }
        },
        Sheet {
            id: reactionDetailsSheet
            Page {
                titleBar: TitleBar {
                    title: backend.i18n.reactionsTitle
                    dismissAction: ActionItem {
                        title: backend.i18n.close
                        onTriggered: {
                            reactionDetailsSheet.close();
                        }
                    }
                }
                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                    background: Color.create(backend.pageBg)
                    layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                    Label {
                        leftMargin: ui.du(2.0)
                        rightMargin: ui.du(2.0)
                        topMargin: ui.du(1.0)
                        bottomMargin: ui.du(0.6)
                        text: backend.i18n.tapToRemove
                        textStyle {
                            fontSize: FontSize.XSmall
                            color: Color.create(backend.secondaryText)
                        }
                    }
                    ListView {
                        scrollRole: ScrollRole.Main
                        horizontalAlignment: HorizontalAlignment.Fill
                        layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                        dataModel: reactionDetailsModel
                        onTriggered: {
                            var item = reactionDetailsModel.data(indexPath);
                            if (item && item.is_self && chatPage.reactionDetailMsgId.length > 0) {
                                backend.reactMessage(chatPage.reactionDetailMsgId, item.emoji);
                                reactionDetailsSheet.close();
                            }
                        }
                        listItemComponents: [
                            ListItemComponent {
                                type: ""
                                Container {
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    leftPadding: ui.du(2.0)
                                    rightPadding: ui.du(2.0)
                                    topPadding: ui.du(1.1)
                                    bottomPadding: ui.du(1.1)
                                    layout: StackLayout { orientation: LayoutOrientation.LeftToRight }
                                    Label {
                                        verticalAlignment: VerticalAlignment.Center
                                        layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                                        text: ListItemData.sender_name || ""
                                        textFormat: TextFormat.Plain
                                        textStyle {
                                            fontSize: FontSize.Medium
                                            fontWeight: ListItemData.is_self ? FontWeight.Bold : FontWeight.Normal
                                            color: Color.create(backend.primaryText)
                                        }
                                    }
                                    Label {
                                        verticalAlignment: VerticalAlignment.Center
                                        text: ListItemData.emoji || ""
                                        textStyle {
                                            fontSize: FontSize.Large
                                        }
                                    }
                                }
                            }
                        ]
                    }
                }
            }
        },
        ArrayDataModel {
            id: mentionModel
        },
        FilePicker {
            id: mediaPicker
            type: FileType.Document | FileType.Music | FileType.Other | FileType.Video | FileType.Picture
            defaultType: FileType.Document
            title: backend.i18n.pickFileTitle
            onFileSelected: {
                if (selectedFiles.length > 0) {
                    backend.sendMedia(selectedFiles[0]);
                }
            }
        },
        ArrayDataModel {
            id: pollOptionsModel
        },
        Sheet {
            id: createPollSheet
            onOpened: {
                pollQuestionField.requestFocus();
            }
            Page {
                titleBar: TitleBar {
                    title: backend.i18n.createPoll
                    dismissAction: ActionItem {
                        title: backend.i18n.cancel
                        onTriggered: {
                            createPollSheet.close();
                        }
                    }
                    acceptAction: ActionItem {
                        title: backend.i18n.create
                        enabled: backend.connected && pollQuestionField.text.trim().length > 0 && ((pollOpt1Field.text.trim().length > 0 ? 1 : 0) + (pollOpt2Field.text.trim().length > 0 ? 1 : 0) + (pollOpt3Field.text.trim().length > 0 ? 1 : 0) + (pollOpt4Field.text.trim().length > 0 ? 1 : 0)) >= 2
                        onTriggered: {
                            var opts = [];
                            if (pollOpt1Field.text.trim().length > 0) {
                                opts.push(pollOpt1Field.text.trim());
                            }
                            if (pollOpt2Field.text.trim().length > 0) {
                                opts.push(pollOpt2Field.text.trim());
                            }
                            if (pollOpt3Field.text.trim().length > 0) {
                                opts.push(pollOpt3Field.text.trim());
                            }
                            if (pollOpt4Field.text.trim().length > 0) {
                                opts.push(pollOpt4Field.text.trim());
                            }
                            backend.createPoll(pollQuestionField.text.trim(), opts);
                            createPollSheet.close();
                        }
                    }
                }
                ScrollView {
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        background: Color.create(backend.pageBg)
                        leftPadding: ui.du(2.0)
                        rightPadding: ui.du(2.0)
                        topPadding: ui.du(1.8)
                        bottomPadding: ui.du(2.0)
                        layout: StackLayout {
                            orientation: LayoutOrientation.TopToBottom
                        }
                        TextField {
                            id: pollQuestionField
                            hintText: backend.i18n.pollQuestionHint
                        }
                        TextField {
                            id: pollOpt1Field
                            topMargin: ui.du(1.4)
                            hintText: backend.i18n.pollOptionHint + " 1"
                        }
                        TextField {
                            id: pollOpt2Field
                            topMargin: ui.du(1.0)
                            hintText: backend.i18n.pollOptionHint + " 2"
                        }
                        TextField {
                            id: pollOpt3Field
                            topMargin: ui.du(1.0)
                            hintText: backend.i18n.pollOptionHint + " 3"
                        }
                        TextField {
                            id: pollOpt4Field
                            topMargin: ui.du(1.0)
                            hintText: backend.i18n.pollOptionHint + " 4"
                        }
                    }
                }
            }
        },
        Sheet {
            id: pollVoteSheet
            Page {
                id: pollVotePage
                titleBar: TitleBar {
                    title: backend.i18n.pollTitle
                    dismissAction: ActionItem {
                        title: backend.i18n.cancel
                        onTriggered: {
                            pollVoteSheet.close();
                        }
                    }
                    acceptAction: ActionItem {
                        title: backend.i18n.save
                        enabled: backend.connected && chatPage.votePollId.length > 0
                        onTriggered: {
                            var ids = [];
                            var cnt = pollOptionsModel.size();
                            for (var i = 0; i < cnt; i++) {
                                var it = pollOptionsModel.value(i);
                                if (it && it.selected && it.id) {
                                    ids.push("" + it.id);
                                }
                            }
                            backend.votePoll(chatPage.votePollId, ids);
                            pollVoteSheet.close();
                        }
                    }
                }
                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                    background: Color.create(backend.pageBg)
                    layout: StackLayout {
                        orientation: LayoutOrientation.TopToBottom
                    }
                    Container {
                        visible: chatPage.votePollQuestion.length > 0
                        horizontalAlignment: HorizontalAlignment.Fill
                        leftPadding: ui.du(2.0)
                        rightPadding: ui.du(2.0)
                        topPadding: ui.du(1.4)
                        bottomPadding: ui.du(1.0)
                        Label {
                            text: chatPage.votePollQuestion
                            textFormat: TextFormat.Plain
                            multiline: true
                            textStyle {
                                fontSize: FontSize.Medium
                                fontWeight: FontWeight.Bold
                                color: Color.create(backend.primaryText)
                            }
                        }
                    }
                    ListView {
                        id: pollOptionsList
                        dataModel: pollOptionsModel
                        scrollRole: ScrollRole.Main
                        layoutProperties: StackLayoutProperties {
                            spaceQuota: 1
                        }
                        onTriggered: {
                            var idx = indexPath[0];
                            var cur = pollOptionsModel.value(idx);
                            if (!cur) {
                                return;
                            }
                            pollOptionsModel.replace(idx, {
                                "id": cur.id,
                                "text": cur.text,
                                "votes": cur.votes,
                                "selected": !cur.selected
                            });
                        }
                        listItemComponents: [
                            ListItemComponent {
                                type: ""
                                Container {
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    leftPadding: ui.du(2.0)
                                    rightPadding: ui.du(2.0)
                                    topPadding: ui.du(1.3)
                                    bottomPadding: ui.du(1.3)
                                    layout: StackLayout {
                                        orientation: LayoutOrientation.LeftToRight
                                    }
                                    Label {
                                        preferredWidth: ui.du(3.2)
                                        verticalAlignment: VerticalAlignment.Center
                                        text: ListItemData.selected ? "✓" : "○"
                                        textStyle {
                                            fontSize: FontSize.Medium
                                            fontWeight: FontWeight.Bold
                                            color: Color.create(ListItemData.selected ? "#2563EB" : backend.secondaryText)
                                        }
                                    }
                                    Label {
                                        layoutProperties: StackLayoutProperties {
                                            spaceQuota: 1
                                        }
                                        verticalAlignment: VerticalAlignment.Center
                                        text: ListItemData.text || ""
                                        textFormat: TextFormat.Plain
                                        multiline: true
                                        textStyle {
                                            fontSize: FontSize.Default
                                            color: Color.create(backend.primaryText)
                                        }
                                    }
                                    Label {
                                        visible: (ListItemData.votes || 0) > 0
                                        leftMargin: ui.du(1.0)
                                        verticalAlignment: VerticalAlignment.Center
                                        text: "(" + ListItemData.votes + ")"
                                        textStyle {
                                            fontSize: FontSize.Small
                                            color: Color.create(backend.secondaryText)
                                        }
                                    }
                                }
                            }
                        ]
                    }
                }
            }
        },
        ArrayDataModel {
            id: forwardModel
        },
        Sheet {
            id: forwardSheet
            Page {
                titleBar: TitleBar {
                    title: backend.i18n.forwardTo
                    dismissAction: ActionItem {
                        title: backend.i18n.cancel
                        onTriggered: {
                            forwardSheet.close();
                        }
                    }
                }
                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                    background: Color.create(backend.pageBg)
                    layout: StackLayout {
                        orientation: LayoutOrientation.TopToBottom
                    }
                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        background: Color.create(backend.surfaceBg)
                        leftPadding: ui.du(1.6)
                        rightPadding: ui.du(1.6)
                        topPadding: ui.du(1.0)
                        bottomPadding: ui.du(1.0)
                        TextField {
                            id: forwardSearchField
                            hintText: backend.i18n.searchHint
                            onTextChanging: {
                                chatPage.rebuildForwardModel(text);
                            }
                        }
                    }
                    ListView {
                        property real scaleZ: backend.compactMode ? 1.0 : 1.4
                        dataModel: forwardModel
                        scrollRole: ScrollRole.Main
                        layoutProperties: StackLayoutProperties {
                            spaceQuota: 1
                        }
                        onTriggered: {
                            var item = forwardModel.data(indexPath);
                            if (item && item.id) {
                                if (chatPage.bulkForwardIds && chatPage.bulkForwardIds.length > 0) {
                                    backend.bulkForwardMessages(chatPage.bulkForwardIds, item.id);
                                    chatPage.exitBulkSelect();
                                } else {
                                    backend.forwardMessage(chatPage.forwardTargetId, item.id);
                                }
                                forwardSheet.close();
                            }
                        }
                        listItemComponents: [
                            ListItemComponent {
                                type: ""
                                Container {
                                    id: fwdRow
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    layout: StackLayout {
                                        orientation: LayoutOrientation.TopToBottom
                                    }
                                    Container {
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        leftPadding: ui.du(1.8 * fwdRow.ListItem.view.scaleZ)
                                        rightPadding: ui.du(1.8 * fwdRow.ListItem.view.scaleZ)
                                        topPadding: ui.du(1.0 * fwdRow.ListItem.view.scaleZ)
                                        bottomPadding: ui.du(1.0 * fwdRow.ListItem.view.scaleZ)
                                        layout: StackLayout {
                                            orientation: LayoutOrientation.LeftToRight
                                        }
                                        Container {
                                            preferredWidth: ui.du(6.0 * fwdRow.ListItem.view.scaleZ)
                                            preferredHeight: ui.du(6.0 * fwdRow.ListItem.view.scaleZ)
                                            rightMargin: ui.du(1.4 * fwdRow.ListItem.view.scaleZ)
                                            verticalAlignment: VerticalAlignment.Center
                                            layout: DockLayout {}
                                            Container {
                                                visible: !ListItemData.avatar_url || ListItemData.avatar_url.length == 0
                                                horizontalAlignment: HorizontalAlignment.Fill
                                                verticalAlignment: VerticalAlignment.Fill
                                                layout: DockLayout {}
                                                ImageView {
                                                    imageSource: "asset:///icons/circle.png"
                                                    filterColor: Color.create(ListItemData.avatar_color || "#0084FF")
                                                    loadEffect: ImageViewLoadEffect.None
                                                    horizontalAlignment: HorizontalAlignment.Fill
                                                    verticalAlignment: VerticalAlignment.Fill
                                                }
                                                Label {
                                                    horizontalAlignment: HorizontalAlignment.Center
                                                    verticalAlignment: VerticalAlignment.Center
                                                    topMargin: 0
                                                    bottomMargin: 0
                                                    text: ListItemData.initials || "?"
                                                    textStyle {
                                                        fontSize: FontSize.Medium
                                                        fontWeight: FontWeight.Bold
                                                        color: Color.White
                                                    }
                                                }
                                            }
                                            ImageView {
                                                visible: ListItemData.avatar_url && ListItemData.avatar_url.length > 0
                                                imageSource: ListItemData.avatar_url || ""
                                                loadEffect: ImageViewLoadEffect.None
                                                scalingMethod: ScalingMethod.AspectFill
                                                preferredWidth: ui.du(6.0 * fwdRow.ListItem.view.scaleZ)
                                                preferredHeight: ui.du(6.0 * fwdRow.ListItem.view.scaleZ)
                                                horizontalAlignment: HorizontalAlignment.Fill
                                                verticalAlignment: VerticalAlignment.Fill
                                            }
                                            ImageView {
                                                visible: backend.lightMode && ListItemData.avatar_url && ListItemData.avatar_url.length > 0
                                                imageSource: "asset:///icons/avatar_ring.png"
                                                filterColor: Color.create("#D1D5DB")
                                                loadEffect: ImageViewLoadEffect.None
                                                horizontalAlignment: HorizontalAlignment.Fill
                                                verticalAlignment: VerticalAlignment.Fill
                                            }
                                        }
                                        Label {
                                            layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                                            verticalAlignment: VerticalAlignment.Center
                                            text: ListItemData.name || ""
                                            textFormat: TextFormat.Plain
                                            topMargin: 0
                                            bottomMargin: 0
                                            textStyle {
                                                fontSize: FontSize.Medium
                                                fontWeight: FontWeight.Bold
                                                color: Color.create(backend.primaryText)
                                            }
                                        }
                                    }
                                    Container {
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        leftPadding: ui.du(9.2 * fwdRow.ListItem.view.scaleZ)
                                        Container {
                                            horizontalAlignment: HorizontalAlignment.Fill
                                            preferredHeight: ui.px(1)
                                            background: Color.create(backend.dividerColor)
                                        }
                                    }
                                }
                            }
                        ]
                    }
                }
            }
        },
        Sheet {
            id: mediaPreviewSheet
            Page {
                titleBar: TitleBar {
                    title: backend.i18n.photoPreviewTitle
                    dismissAction: ActionItem {
                        title: backend.i18n.cancel
                        onTriggered: { mediaPreviewSheet.close(); }
                    }
                    acceptAction: ActionItem {
                        title: backend.i18n.send
                        enabled: !backend.mediaPreviewBusy && backend.mediaPreviewPath.length > 0
                        onTriggered: {
                            var cap = mediaPreviewCaption.text.trim();
                            backend.sendMediaWithCaption(backend.mediaPreviewPath, cap);
                            if (cap.length > 0 && composer.text.trim() === cap) {
                                chatPage.clearComposer();
                            }
                            mediaPreviewSheet.close();
                        }
                    }
                }
                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                    background: Color.create(backend.pageBg)
                    layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                        background: Color.Black
                        layout: DockLayout {}
                        ImageView {
                            imageSource: backend.mediaPreviewUrl
                            loadEffect: ImageViewLoadEffect.None
                            scalingMethod: ScalingMethod.AspectFit
                            horizontalAlignment: HorizontalAlignment.Fill
                            verticalAlignment: VerticalAlignment.Fill
                        }
                    }
                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        background: Color.create(backend.composerBarBg)
                        leftPadding: ui.du(1.4)
                        rightPadding: ui.du(1.4)
                        topPadding: ui.du(1.0)
                        bottomPadding: ui.du(1.2)
                        layout: StackLayout { orientation: LayoutOrientation.LeftToRight }
                        Button {
                            rightMargin: ui.du(0.8)
                            text: backend.i18n.rotatePhoto
                            enabled: !backend.mediaPreviewBusy
                            focusPolicy: FocusPolicy.None
                            onClicked: { backend.rotatePreviewImage(); }
                        }
                        TextField {
                            id: mediaPreviewCaption
                            hintText: backend.i18n.captionHint
                            textStyle.base: chatPage.emojiStyle
                            layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                        }
                    }
                }
            }
        },
        Sheet {
            id: locationSheet
            Page {
                titleBar: TitleBar {
                    title: backend.i18n.attachLocation
                    dismissAction: ActionItem {
                        title: backend.i18n.cancel
                        onTriggered: { locationSheet.close(); }
                    }
                }
                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                    background: Color.create(backend.pageBg)
                    StandardListItem {
                        title: backend.i18n.attachLocation
                        gestureHandlers: [ TapHandler { onTapped: { backend.sendCurrentLocation(); locationSheet.close(); } } ]
                    }
                    StandardListItem {
                        title: backend.i18n.liveLocation15m
                        gestureHandlers: [ TapHandler { onTapped: { backend.startLiveLocation(15); locationSheet.close(); } } ]
                    }
                    StandardListItem {
                        title: backend.i18n.liveLocation30m
                        gestureHandlers: [ TapHandler { onTapped: { backend.startLiveLocation(30); locationSheet.close(); } } ]
                    }
                }
            }
        }
    ]
}
