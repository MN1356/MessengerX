import bb.cascades 1.4

Page {
    id: metaAiPage
    actionBarVisibility: ChromeVisibility.Hidden
    property string boundThreadId: "156025504001094"
    property variant emojiStyle
    property bool imagineMode: false
    property real pageWidth: ui.du(90)
    property string draftText: ""
    property bool hasDraftText: false

    signal backRequested()
    signal openImageRequested(string url)

    function cleanup() {
        backend.messageSent.disconnect(metaAiPage.clearComposer);
    }

    onCreationCompleted: {
        backend.messageSent.connect(metaAiPage.clearComposer);
    }

    function clearComposer() {
        aiComposer.text = "";
        metaAiPage.draftText = "";
        metaAiPage.hasDraftText = false;
        aiComposer.requestFocus();
    }

    function submitPrompt() {
        var raw = metaAiPage.draftText.length > 0 ? metaAiPage.draftText : aiComposer.text;
        var trimmed = raw ? raw.trim() : "";
        if (trimmed.length === 0 || !backend.connected) {
            return;
        }
        var payload = trimmed;
        if (metaAiPage.imagineMode && trimmed.toLowerCase().indexOf("/imagine") !== 0) {
            payload = "/imagine " + trimmed;
        }
        backend.sendMessage(payload);
        aiComposer.requestFocus();
    }

    function fillStarter(prefix, isImagine) {
        if (isImagine) {
            metaAiPage.imagineMode = !metaAiPage.imagineMode;
            aiComposer.requestFocus();
            return;
        }
        metaAiPage.imagineMode = false;
        aiComposer.text = prefix;
        metaAiPage.draftText = prefix;
        metaAiPage.hasDraftText = prefix.trim().length > 0;
        aiComposer.requestFocus();
    }

    Container {
        horizontalAlignment: HorizontalAlignment.Fill
        verticalAlignment: VerticalAlignment.Fill
        background: Color.create(backend.pageBg)
        layout: StackLayout {
            orientation: LayoutOrientation.TopToBottom
        }
        attachedObjects: [
            LayoutUpdateHandler {
                onLayoutFrameChanged: {
                    if (layoutFrame.width > 0) {
                        metaAiPage.pageWidth = layoutFrame.width;
                    }
                }
            }
        ]

        // Top Meta AI Header
        Container {
            horizontalAlignment: HorizontalAlignment.Fill
            background: Color.create(backend.surfaceBg)
            leftPadding: ui.du(1.2)
            rightPadding: ui.du(1.4)
            topPadding: ui.du(1.0)
            bottomPadding: ui.du(1.0)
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
                            metaAiPage.backRequested();
                        }
                    }
                ]
                keyListeners: [
                    KeyListener {
                        onKeyReleased: {
                            if (event.key == 13 || event.key == 10) {
                                metaAiPage.backRequested();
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

            Container {
                preferredWidth: ui.du(5.6)
                preferredHeight: ui.du(5.6)
                verticalAlignment: VerticalAlignment.Center
                layout: DockLayout {
                }
                ImageView {
                    imageSource: "asset:///icons/circle.png"
                    filterColor: Color.create("#6366F1")
                    loadEffect: ImageViewLoadEffect.None
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                }
                ImageView {
                    imageSource: "asset:///icons/circle.png"
                    filterColor: Color.create("#06B6D4")
                    loadEffect: ImageViewLoadEffect.None
                    preferredWidth: ui.du(2.8)
                    preferredHeight: ui.du(2.8)
                    horizontalAlignment: HorizontalAlignment.Center
                    verticalAlignment: VerticalAlignment.Center
                }
            }

            Container {
                leftPadding: ui.du(1.2)
                verticalAlignment: VerticalAlignment.Center
                layoutProperties: StackLayoutProperties {
                    spaceQuota: 1
                }
                layout: StackLayout {
                    orientation: LayoutOrientation.TopToBottom
                }
                Label {
                    text: backend.i18n.metaAI
                    topMargin: 0
                    bottomMargin: 0
                    textStyle {
                        fontSize: FontSize.Medium
                        fontWeight: FontWeight.Bold
                        color: Color.create(backend.primaryText)
                    }
                }
                Label {
                    text: backend.i18n.aiWelcome
                    topMargin: ui.du(0.1)
                    bottomMargin: 0
                    textStyle {
                        fontSize: FontSize.XXSmall
                        color: Color.create(backend.secondaryText)
                    }
                }
            }

            Button {
                verticalAlignment: VerticalAlignment.Center
                text: (metaAiPage.imagineMode ? "✓ " : "") + backend.i18n.imagine
                appearance: metaAiPage.imagineMode ? ControlAppearance.Primary : ControlAppearance.Default
                focusPolicy: FocusPolicy.None
                onClicked: {
                    metaAiPage.imagineMode = !metaAiPage.imagineMode;
                    aiComposer.requestFocus();
                }
            }
        }

        Container {
            horizontalAlignment: HorizontalAlignment.Fill
            preferredHeight: ui.px(1)
            background: Color.create(backend.dividerColor)
        }

        // Conversation List
        ListView {
            id: aiMsgList
            property variant emojiStyle: metaAiPage.emojiStyle
            property real bubbleMaxW: Math.round(metaAiPage.pageWidth * 5.0 / 9.0)
            scrollRole: ScrollRole.Main
            horizontalAlignment: HorizontalAlignment.Fill
            layoutProperties: StackLayoutProperties {
                spaceQuota: 1
            }
            layout: StackListLayout {
                orientation: LayoutOrientation.BottomToTop
            }
            dataModel: backend.messagesModel

            onTouch: {
                if (event.isDown()) {
                    aiComposer.loseFocus();
                }
            }

            attachedObjects: [
                ListScrollStateHandler {
                    id: aiScrollHandler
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
                }
            ]

            function itemType(data, indexPath) {
                if (data && data.row_type == "date") {
                    return "date";
                }
                return "msg";
            }

            function sendSuggestion(text) {
                if (text && text.length > 0 && backend.connected) {
                    backend.sendMessage(text);
                }
            }

            function openPhoto(url) {
                if (url && url.length > 0) {
                    metaAiPage.openImageRequested(url);
                }
            }

            function copyText(text) {
                backend.copyText(text);
            }

            function photoDispW(w, h) {
                var maxW = Math.max(ui.du(20), aiMsgList.bubbleMaxW - ui.du(3));
                if (!w || !h || w <= 0 || h <= 0) {
                    return Math.min(ui.du(36), maxW);
                }
                var maxH = ui.du(44);
                var scale = Math.min(maxW / w, maxH / h);
                if (scale > 1.8) {
                    scale = 1.8;
                }
                return Math.max(ui.du(12), Math.round(w * scale));
            }

            function photoDispH(w, h) {
                var maxW = Math.max(ui.du(20), aiMsgList.bubbleMaxW - ui.du(3));
                if (!w || !h || w <= 0 || h <= 0) {
                    return Math.min(ui.du(36), maxW);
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
                        preferredHeight: ui.du(4.4)
                        leftPadding: ui.du(2)
                        rightPadding: ui.du(2)
                        layout: StackLayout {
                            orientation: LayoutOrientation.LeftToRight
                        }
                        Container {
                            verticalAlignment: VerticalAlignment.Center
                            preferredHeight: ui.px(1)
                            background: Color.create(backend.dividerColor)
                            layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                        }
                        Label {
                            leftMargin: ui.du(1.2)
                            rightMargin: ui.du(1.2)
                            verticalAlignment: VerticalAlignment.Center
                            text: ListItemData.date_label || ""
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
                            layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                        }
                    }
                },
                ListItemComponent {
                    type: "msg"
                    Container {
                        id: aiRow
                        horizontalAlignment: HorizontalAlignment.Fill
                        leftPadding: ui.du(1.4)
                        rightPadding: ui.du(1.4)
                        topPadding: ui.du(0.6)
                        bottomPadding: ui.du(0.6)
                        layout: StackLayout {
                            orientation: LayoutOrientation.TopToBottom
                        }

                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            layout: StackLayout {
                                orientation: LayoutOrientation.LeftToRight
                            }

                            Container {
                                visible: ListItemData.is_self
                                layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                            }

                            Container {
                                maxWidth: aiRow.ListItem.view.bubbleMaxW
                                layout: DockLayout {
                                }

                                ImageView {
                                    visible: ListItemData.is_self
                                    imageSource: "asset:///icons/msg_out_tail_glow.amd"
                                    loadEffect: ImageViewLoadEffect.None
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    verticalAlignment: VerticalAlignment.Fill
                                }

                                ImageView {
                                    visible: !ListItemData.is_self
                                    imageSource: "asset:///icons/msg_in_tail.amd"
                                    filterColor: Color.create(backend.incomingBubbleBg)
                                    loadEffect: ImageViewLoadEffect.None
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    verticalAlignment: VerticalAlignment.Fill
                                }

                                Container {
                                    leftPadding: ui.du(1.35)
                                    rightPadding: ui.du(1.35)
                                    topPadding: ui.du(0.85)
                                    bottomPadding: ui.du(0.85) + ui.px(16)
                                    layout: StackLayout {
                                        orientation: LayoutOrientation.TopToBottom
                                    }
                                    contextActions: [
                                        ActionSet {
                                            actions: [
                                                ActionItem {
                                                    title: backend.i18n.copyText
                                                    imageSource: "asset:///icons/ic_copy.png"
                                                    enabled: (ListItemData.text && ListItemData.text.length > 0) || (ListItemData.link_title && ListItemData.link_title.length > 0)
                                                    onTriggered: {
                                                        aiRow.ListItem.view.copyText(ListItemData.text || ListItemData.link_title || "");
                                                    }
                                                }
                                            ]
                                        }
                                    ]

                                    Container {
                                        visible: ListItemData.image_url && ListItemData.image_url.length > 0
                                        bottomPadding: ((ListItemData.text && ListItemData.text.length > 0) || (ListItemData.link_title && ListItemData.link_title.length > 0)) ? ui.du(0.7) : 0
                                        gestureHandlers: [
                                            TapHandler {
                                                onTapped: {
                                                    aiRow.ListItem.view.openPhoto(ListItemData.image_url);
                                                }
                                            }
                                        ]
                                        ImageView {
                                            imageSource: ListItemData.image_url || ""
                                            loadEffect: ImageViewLoadEffect.None
                                            scalingMethod: ScalingMethod.AspectFit
                                            preferredWidth: aiRow.ListItem.view.photoDispW(ListItemData.image_w, ListItemData.image_h)
                                            preferredHeight: aiRow.ListItem.view.photoDispH(ListItemData.image_w, ListItemData.image_h)
                                        }
                                    }

                                    Container {
                                        visible: (ListItemData.text && ListItemData.text.length > 0) || (ListItemData.link_title && ListItemData.link_title.length > 0)
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        Label {
                                            horizontalAlignment: HorizontalAlignment.Fill
                                            text: ListItemData.text || ListItemData.link_title || ""
                                            textFormat: TextFormat.Plain
                                            multiline: true
                                            topMargin: 0
                                            bottomMargin: 0
                                            textStyle {
                                                base: aiRow.ListItem.view.emojiStyle
                                                fontSize: backend.fontSizeLevel == 0 ? FontSize.Small : (backend.fontSizeLevel == 2 ? FontSize.Large : (backend.fontSizeLevel == 3 ? FontSize.XLarge : (backend.fontSizeLevel == 4 ? FontSize.XXLarge : FontSize.Medium)))
                                                color: Color.create(ListItemData.is_self ? "#FFFFFF" : backend.incomingText)
                                            }
                                        }
                                    }

                                    Label {
                                        visible: ListItemData.show_time && ListItemData.timeLabel && ListItemData.timeLabel.length > 0
                                        horizontalAlignment: HorizontalAlignment.Right
                                        text: ListItemData.timeLabel || ""
                                        topMargin: ui.du(0.35)
                                        bottomMargin: 0
                                        textStyle {
                                            fontSize: FontSize.XXSmall
                                            color: Color.create(ListItemData.is_self ? "#D6EAFF" : backend.secondaryText)
                                        }
                                    }
                                }
                            }
                        }

                        // Follow-up Suggestion Chips from Meta AI XMA
                        Container {
                            visible: !ListItemData.is_self && ListItemData.suggestions && ListItemData.suggestions.length > 0
                            topPadding: ui.du(0.55)
                            leftPadding: ui.du(0.2)
                            rightPadding: ui.du(4.0)
                            layout: StackLayout {
                                orientation: LayoutOrientation.TopToBottom
                            }
                            Button {
                                visible: ListItemData.suggestions && ListItemData.suggestions.length > 0
                                horizontalAlignment: HorizontalAlignment.Left
                                text: (ListItemData.suggestions && ListItemData.suggestions.length > 0) ? ListItemData.suggestions[0] : ""
                                enabled: backend.connected
                                focusPolicy: FocusPolicy.None
                                onClicked: {
                                    aiRow.ListItem.view.sendSuggestion(ListItemData.suggestions[0]);
                                }
                            }
                            Button {
                                visible: ListItemData.suggestions && ListItemData.suggestions.length > 1
                                topMargin: ui.du(0.4)
                                horizontalAlignment: HorizontalAlignment.Left
                                text: (ListItemData.suggestions && ListItemData.suggestions.length > 1) ? ListItemData.suggestions[1] : ""
                                enabled: backend.connected
                                focusPolicy: FocusPolicy.None
                                onClicked: {
                                    aiRow.ListItem.view.sendSuggestion(ListItemData.suggestions[1]);
                                }
                            }
                            Button {
                                visible: ListItemData.suggestions && ListItemData.suggestions.length > 2
                                topMargin: ui.du(0.4)
                                horizontalAlignment: HorizontalAlignment.Left
                                text: (ListItemData.suggestions && ListItemData.suggestions.length > 2) ? ListItemData.suggestions[2] : ""
                                enabled: backend.connected
                                focusPolicy: FocusPolicy.None
                                onClicked: {
                                    aiRow.ListItem.view.sendSuggestion(ListItemData.suggestions[2]);
                                }
                            }
                        }
                    }
                }
            ]
        }

        // Imagine active indicator
        Container {
            visible: metaAiPage.imagineMode
            horizontalAlignment: HorizontalAlignment.Fill
            background: Color.create(backend.surfaceBg)
            leftPadding: ui.du(1.6)
            rightPadding: ui.du(1.4)
            topPadding: ui.du(0.6)
            bottomPadding: ui.du(0.6)
            layout: StackLayout {
                orientation: LayoutOrientation.LeftToRight
            }
            Label {
                verticalAlignment: VerticalAlignment.Center
                layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                text: "\uD83C\uDFA8 /imagine"
                textStyle {
                    fontSize: FontSize.XSmall
                    fontWeight: FontWeight.Bold
                    color: Color.create("#6366F1")
                }
            }
            Button {
                text: backend.i18n.cancel
                focusPolicy: FocusPolicy.None
                onClicked: {
                    metaAiPage.imagineMode = false;
                }
            }
        }

        Container {
            horizontalAlignment: HorizontalAlignment.Fill
            preferredHeight: backend.lightMode ? ui.px(2) : ui.px(1)
            background: Color.create(backend.dividerColor)
        }

        // Starter Prompt Chips
        Container {
            horizontalAlignment: HorizontalAlignment.Fill
            background: Color.create(backend.composerBarBg)
            leftPadding: ui.du(1.2)
            rightPadding: ui.du(1.2)
            topPadding: ui.du(0.6)
            bottomPadding: ui.du(0.3)
            ScrollView {
                scrollViewProperties {
                    scrollMode: ScrollMode.Horizontal
                    overScrollEffectMode: OverScrollEffectMode.None
                }
                Container {
                    layout: StackLayout {
                        orientation: LayoutOrientation.LeftToRight
                    }
                    Button {
                        rightMargin: ui.du(0.8)
                        text: backend.i18n.imagine
                        appearance: metaAiPage.imagineMode ? ControlAppearance.Primary : ControlAppearance.Default
                        focusPolicy: FocusPolicy.None
                        onClicked: {
                            metaAiPage.fillStarter("", true);
                        }
                    }
                    Button {
                        rightMargin: ui.du(0.8)
                        text: backend.i18n.aiChipSummarize.replace(/[:\s]+$/, "")
                        focusPolicy: FocusPolicy.None
                        onClicked: {
                            metaAiPage.fillStarter(backend.i18n.aiChipSummarize, false);
                        }
                    }
                    Button {
                        rightMargin: ui.du(0.8)
                        text: backend.i18n.aiChipTranslate.replace(/[:\s]+$/, "")
                        focusPolicy: FocusPolicy.None
                        onClicked: {
                            metaAiPage.fillStarter(backend.i18n.aiChipTranslate, false);
                        }
                    }
                    Button {
                        text: backend.i18n.aiChipWrite.replace(/[:\s]+$/, "")
                        focusPolicy: FocusPolicy.None
                        onClicked: {
                            metaAiPage.fillStarter(backend.i18n.aiChipWrite, false);
                        }
                    }
                }
            }
        }

        // Bottom Composer
        Container {
            horizontalAlignment: HorizontalAlignment.Fill
            background: Color.create(backend.composerBarBg)
            leftPadding: ui.du(1.2)
            rightPadding: ui.du(1.2)
            topPadding: ui.du(0.9)
            bottomPadding: ui.du(0.9)
            layout: StackLayout {
                orientation: LayoutOrientation.LeftToRight
            }

            Container {
                layoutProperties: StackLayoutProperties { spaceQuota: 1 }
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
                    leftPadding: ui.du(1.3)
                    rightPadding: ui.du(1.1)
                    topPadding: ui.du(0.2)
                    bottomPadding: ui.du(0.2)
                    TextField {
                        id: aiComposer
                        hintText: metaAiPage.imagineMode ? backend.i18n.imagineHint : backend.i18n.askMetaAI
                        inputMode: TextFieldInputMode.Chat
                        minHeight: ui.du(6.2)
                        backgroundVisible: false
                        focusHighlightEnabled: false
                        textStyle.base: metaAiPage.emojiStyle
                        textStyle.color: Color.create(backend.primaryText)
                        onTextChanging: {
                            metaAiPage.draftText = text;
                            metaAiPage.hasDraftText = text.trim().length > 0;
                        }
                        input {
                            submitKey: SubmitKey.Send
                            submitKeyFocusBehavior: SubmitKeyFocusBehavior.Keep
                            onSubmitted: {
                                metaAiPage.submitPrompt();
                            }
                        }
                    }
                }
            }

            Container {
                leftPadding: ui.du(0.8)
                verticalAlignment: VerticalAlignment.Center
                ImageButton {
                    defaultImageSource: "asset:///icons/btn_send_default.png"
                    pressedImageSource: "asset:///icons/btn_send_pressed.png"
                    disabledImageSource: "asset:///icons/btn_send_disabled.png"
                    preferredWidth: ui.du(6.6)
                    preferredHeight: ui.du(6.6)
                    enabled: backend.connected && metaAiPage.hasDraftText
                    focusPolicy: FocusPolicy.None
                    onClicked: {
                        metaAiPage.submitPrompt();
                    }
                }
            }
        }
    }
}
