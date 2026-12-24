import bb.cascades 1.4
import bb.cascades.pickers 1.0
import bb.system 1.2

Sheet {
    id: threadInfoSheet
    property variant emojiStyle
    property real z: (backend.deviceModel.indexOf("Passport") >= 0 ? 1.16 : 1.0)
    property string fgPrimary: backend.primaryText
    property string fgSecondary: backend.secondaryText
    property string fgTertiary: backend.lightMode ? "#828282" : "#7D7D7D"
    property string hairlineColor: backend.dividerColor
    property string iconTone: backend.lightMode ? "#111827" : "#F3F4F6"
    property string surfaceCircle: backend.lightMode ? "#EFEFEF" : "#262626"
    property string accentInfo: backend.lightMode ? "#087099" : "#00A8DF"

    property bool showSearch: false
    property int searchCount: 0
    property string selectedMemberId: ""
    property string selectedMemberName: ""
    property bool selectedMemberAdmin: false
    property string nicknameTargetId: ""
    property string nicknameTargetName: ""

    signal unlockPinRequested()
    signal openImageRequested(string url)
    signal jumpToMessageRequested(string messageId)

    onCreationCompleted: {
        backend.activeThreadChanged.connect(threadInfoSheet.syncParticipants);
        threadInfoSheet.syncParticipants();
        if (backend.activeThreadIsGroup) {
            backend.refreshActiveThreadInfo();
        }
    }

    function syncParticipants() {
        participantsModel.clear();
        var list = backend.activeThreadParticipants;
        for (var i = 0; i < list.length; ++i) {
            participantsModel.append(list[i]);
        }
    }

    function openMediaPage() {
        var p = threadMediaPageDef.createObject();
        if (!p) {
            return;
        }
        p.sheet = threadInfoSheet;
        threadInfoNav.push(p);
    }

    function runSearch(query) {
        searchModel.clear();
        var items = backend.searchActiveMessages(query);
        for (var i = 0; i < items.length; ++i) {
            searchModel.append(items[i]);
        }
        threadInfoSheet.searchCount = items.length;
    }

    function memberInitial(name) {
        if (!name || name.length === 0) {
            return "?";
        }
        return name.charAt(0).toUpperCase();
    }

    onClosed: {
        backend.activeThreadChanged.disconnect(threadInfoSheet.syncParticipants);
        threadInfoSheet.destroy();
    }

    NavigationPane {
        id: threadInfoNav

        onPopTransitionEnded: {
            if (page && page != mainThreadInfoPage) {
                page.destroy();
            }
        }

        Page {
            id: mainThreadInfoPage
            titleBar: TitleBar {
            title: backend.i18n.chatInfo
            dismissAction: ActionItem {
                title: backend.i18n.close
                onTriggered: {
                    threadInfoSheet.close();
                }
            }
        }

        Container {
            horizontalAlignment: HorizontalAlignment.Fill
            verticalAlignment: VerticalAlignment.Fill
            background: Color.create(backend.pageBg)

            ScrollView {
                scrollRole: ScrollRole.Main
                scrollViewProperties.scrollMode: ScrollMode.Vertical
                horizontalAlignment: HorizontalAlignment.Fill
                verticalAlignment: VerticalAlignment.Fill

                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    background: Color.create(backend.pageBg)
                    bottomPadding: ui.du(2.4)

                    // ── Native BB10 Profile Masthead (Contacts / BBM style) ──
                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        leftPadding: ui.du(2.4)
                        rightPadding: ui.du(2.4)
                        topPadding: ui.du(2.0)
                        bottomPadding: ui.du(1.6)
                        layout: StackLayout {
                            orientation: LayoutOrientation.TopToBottom
                        }

                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            layout: StackLayout {
                                orientation: LayoutOrientation.LeftToRight
                            }

                            // Avatar
                            Container {
                                verticalAlignment: VerticalAlignment.Center
                                preferredWidth: ui.du(9.6)
                                preferredHeight: ui.du(9.6)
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
                                        filterColor: backend.activeThreadAvatarBg.length > 0 ? Color.create(backend.activeThreadAvatarBg) : Color.create("#0092CC")
                                        loadEffect: ImageViewLoadEffect.None
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        verticalAlignment: VerticalAlignment.Fill
                                    }
                                    Label {
                                        horizontalAlignment: HorizontalAlignment.Center
                                        verticalAlignment: VerticalAlignment.Center
                                        topMargin: 0
                                        bottomMargin: 0
                                        text: backend.activeThreadInitials
                                        textStyle {
                                            fontSize: FontSize.XLarge
                                            fontWeight: FontWeight.Bold
                                            color: Color.White
                                        }
                                    }
                                }

                                ImageView {
                                    visible: backend.activeThreadAvatarUrl.length > 0
                                    imageSource: backend.activeThreadAvatarUrl
                                    loadEffect: ImageViewLoadEffect.None
                                    scalingMethod: ScalingMethod.AspectFill
                                    preferredWidth: ui.du(9.6)
                                    preferredHeight: ui.du(9.6)
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    verticalAlignment: VerticalAlignment.Fill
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
                                    preferredWidth: ui.du(2.6)
                                    preferredHeight: ui.du(2.6)
                                    layout: DockLayout {
                                    }
                                    ImageView {
                                        imageSource: "asset:///icons/circle.png"
                                        filterColor: Color.create(backend.pageBg)
                                        loadEffect: ImageViewLoadEffect.None
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        verticalAlignment: VerticalAlignment.Fill
                                    }
                                    ImageView {
                                        imageSource: "asset:///icons/circle.png"
                                        filterColor: Color.create("#22C55E")
                                        loadEffect: ImageViewLoadEffect.None
                                        preferredWidth: ui.du(1.8)
                                        preferredHeight: ui.du(1.8)
                                        horizontalAlignment: HorizontalAlignment.Center
                                        verticalAlignment: VerticalAlignment.Center
                                    }
                                }
                            }

                            // Name + Status + Description
                            Container {
                                layoutProperties: StackLayoutProperties {
                                    spaceQuota: 1
                                }
                                leftPadding: ui.du(1.8)
                                verticalAlignment: VerticalAlignment.Center
                                layout: StackLayout {
                                    orientation: LayoutOrientation.TopToBottom
                                }

                                Container {
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    layout: StackLayout {
                                        orientation: LayoutOrientation.LeftToRight
                                    }
                                    Label {
                                        verticalAlignment: VerticalAlignment.Center
                                        topMargin: 0
                                        bottomMargin: 0
                                        text: backend.activeThreadName
                                        textFormat: TextFormat.Plain
                                        multiline: true
                                        textStyle {
                                            base: SystemDefaults.TextStyles.BigText
                                            fontWeight: FontWeight.Bold
                                            color: Color.create(threadInfoSheet.fgPrimary)
                                        }
                                    }
                                    Container {
                                        visible: backend.activeThreadEncrypted
                                        leftPadding: ui.du(0.6)
                                        verticalAlignment: VerticalAlignment.Center
                                        ImageView {
                                            imageSource: "asset:///icons/ic_lock.png"
                                            filterColor: Color.create(threadInfoSheet.accentInfo)
                                            loadEffect: ImageViewLoadEffect.None
                                            preferredWidth: ui.du(2.2)
                                            preferredHeight: ui.du(2.2)
                                        }
                                    }
                                }

                                Label {
                                    visible: backend.activeThreadStatusText.length > 0
                                    topMargin: ui.du(0.2)
                                    bottomMargin: 0
                                    text: backend.activeThreadStatusText
                                    textStyle {
                                        base: SystemDefaults.TextStyles.SubtitleText
                                        color: Color.create(threadInfoSheet.fgSecondary)
                                    }
                                }

                                Label {
                                    visible: backend.activeThreadDescription.length > 0
                                    topMargin: ui.du(0.25)
                                    bottomMargin: 0
                                    multiline: true
                                    text: backend.activeThreadDescription
                                    textStyle {
                                        base: SystemDefaults.TextStyles.SmallText
                                        color: Color.create(threadInfoSheet.fgSecondary)
                                    }
                                }
                            }
                        }

                        // Inline Search in Conversation Panel
                        Container {
                            visible: threadInfoSheet.showSearch
                            topPadding: ui.du(1.8 * threadInfoSheet.z)
                            horizontalAlignment: HorizontalAlignment.Fill

                            Container {
                                horizontalAlignment: HorizontalAlignment.Fill
                                layout: StackLayout {
                                    orientation: LayoutOrientation.LeftToRight
                                }
                                TextField {
                                    id: chatSearchField
                                    hintText: backend.i18n.searchMessagesHint
                                    verticalAlignment: VerticalAlignment.Center
                                    layoutProperties: StackLayoutProperties {
                                        spaceQuota: 1
                                    }
                                    input.submitKey: SubmitKey.Search
                                    onTextChanging: {
                                        threadInfoSheet.runSearch(text);
                                    }
                                }
                                Container {
                                    preferredWidth: ui.du(6.2)
                                    preferredHeight: ui.du(6.2)
                                    leftMargin: ui.du(0.5)
                                    verticalAlignment: VerticalAlignment.Center
                                    layout: DockLayout {
                                    }
                                    gestureHandlers: [
                                        TapHandler {
                                            onTapped: {
                                                chatSearchField.text = "";
                                                threadInfoSheet.showSearch = false;
                                            }
                                        }
                                    ]
                                    Label {
                                        text: "\u2715"
                                        topMargin: 0
                                        bottomMargin: 0
                                        horizontalAlignment: HorizontalAlignment.Center
                                        verticalAlignment: VerticalAlignment.Center
                                        textStyle {
                                            fontSize: FontSize.Medium
                                            fontWeight: FontWeight.Bold
                                            color: Color.create(threadInfoSheet.fgSecondary)
                                        }
                                    }
                                }
                            }

                            Label {
                                visible: chatSearchField.text.trim().length > 0 && threadInfoSheet.searchCount == 0
                                topMargin: ui.du(1.0)
                                bottomMargin: 0
                                text: backend.i18n.noSearchResults
                                textStyle {
                                    base: SystemDefaults.TextStyles.SmallText
                                    color: Color.create(threadInfoSheet.fgSecondary)
                                }
                            }

                            ListView {
                                id: searchResultsList
                                property variant emojiStyle: threadInfoSheet.emojiStyle
                                visible: threadInfoSheet.searchCount > 0
                                horizontalAlignment: HorizontalAlignment.Fill
                                topMargin: ui.du(0.8)
                                preferredHeight: ui.du(34 * threadInfoSheet.z)
                                dataModel: ArrayDataModel {
                                    id: searchModel
                                }
                                function openResult(item) {
                                    if (!item) {
                                        return;
                                    }
                                    if (item.id && item.id.length > 0) {
                                        threadInfoSheet.jumpToMessageRequested(item.id);
                                        threadInfoSheet.close();
                                        return;
                                    }
                                    if (item.image_url && item.image_url.length > 0) {
                                        threadInfoSheet.openImageRequested(item.image_url);
                                    } else if (item.file_path && item.file_path.length > 0) {
                                        backend.openFile(item.file_path, item.file_name, item.file_mime);
                                    } else if (item.link_url && item.link_url.length > 0) {
                                        backend.openUrl(item.link_url);
                                    }
                                }
                                listItemComponents: [
                                    ListItemComponent {
                                        type: ""
                                        Container {
                                            id: searchRow
                                            horizontalAlignment: HorizontalAlignment.Fill
                                            topPadding: ui.du(0.9)
                                            bottomPadding: ui.du(0.9)
                                            gestureHandlers: [
                                                TapHandler {
                                                    onTapped: {
                                                        searchRow.ListItem.view.openResult(ListItemData);
                                                    }
                                                }
                                            ]
                                            Label {
                                                topMargin: 0
                                                bottomMargin: 0
                                                text: ListItemData.sender_name + "  \u00B7  " + ListItemData.timeLabel
                                                textStyle {
                                                    base: SystemDefaults.TextStyles.SmallText
                                                    color: Color.create("#00A8DF")
                                                }
                                            }
                                            Label {
                                                topMargin: ui.du(0.2)
                                                bottomMargin: 0
                                                text: ListItemData.text
                                                textFormat: TextFormat.Plain
                                                multiline: true
                                                textStyle {
                                                    base: searchRow.ListItem.view.emojiStyle
                                                    fontSize: FontSize.Small
                                                    color: Color.create(backend.primaryText)
                                                }
                                            }
                                            Container {
                                                topMargin: ui.du(0.8)
                                                horizontalAlignment: HorizontalAlignment.Fill
                                                preferredHeight: ui.px(1)
                                                background: Color.create(backend.lightMode ? "#E6E6E6" : "#242424")
                                            }
                                        }
                                    }
                                ]
                            }
                        }
                    }

                    // ── Section 1: Customization & Media ─────────────────
                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        leftPadding: ui.du(2.4)
                        rightPadding: ui.du(2.4)
                        topPadding: ui.du(2.0)
                        layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                        Label {
                            text: backend.i18n.moreActions.toUpperCase()
                            bottomMargin: ui.du(0.7)
                            textStyle {
                                fontSize: FontSize.XSmall
                                fontWeight: FontWeight.Normal
                                color: Color.create(backend.secondaryText)
                            }
                        }
                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            preferredHeight: ui.px(1)
                            background: Color.create(backend.dividerColor)
                        }
                    }

                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        layout: StackLayout { orientation: LayoutOrientation.TopToBottom }

                        // Chat Bubble Accent Color (circular swatches + active checkmark)
                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            leftPadding: ui.du(2.4)
                            rightPadding: ui.du(2.4)
                            topPadding: ui.du(1.4)
                            bottomPadding: ui.du(1.4)

                            Label {
                                topMargin: 0
                                bottomMargin: 0
                                text: backend.i18n.chatColor
                                textStyle {
                                    fontSize: FontSize.Medium
                                    fontWeight: FontWeight.Normal
                                    color: Color.create(threadInfoSheet.fgPrimary)
                                }
                            }

                            // Row 1: 6 Messenger theme swatches
                            Container {
                                topPadding: ui.du(1.0)
                                horizontalAlignment: HorizontalAlignment.Fill
                                layout: StackLayout {
                                    orientation: LayoutOrientation.LeftToRight
                                }

                                // Swatch 1: #0084FF
                                Container {
                                    preferredWidth: ui.du(5.0)
                                    preferredHeight: ui.du(5.0)
                                    rightMargin: ui.du(1.2)
                                    layout: DockLayout {}
                                    gestureHandlers: [ TapHandler { onTapped: { backend.setThreadAccentColor(backend.activeThreadId, "#0084FF"); } } ]
                                    ImageView {
                                        imageSource: "asset:///icons/circle.png"
                                        filterColor: Color.create("#0084FF")
                                        loadEffect: ImageViewLoadEffect.None
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        verticalAlignment: VerticalAlignment.Fill
                                    }
                                    Label {
                                        visible: backend.activeThreadAccentColor === "#0084FF" || backend.activeThreadAccentColor.length === 0
                                        text: "\u2713"
                                        topMargin: 0
                                        bottomMargin: 0
                                        horizontalAlignment: HorizontalAlignment.Center
                                        verticalAlignment: VerticalAlignment.Center
                                        textStyle { fontSize: FontSize.Small; fontWeight: FontWeight.Bold; color: Color.White }
                                    }
                                }

                                // Swatch 2: #4F46E5
                                Container {
                                    preferredWidth: ui.du(5.0)
                                    preferredHeight: ui.du(5.0)
                                    rightMargin: ui.du(1.2)
                                    layout: DockLayout {}
                                    gestureHandlers: [ TapHandler { onTapped: { backend.setThreadAccentColor(backend.activeThreadId, "#4F46E5"); } } ]
                                    ImageView {
                                        imageSource: "asset:///icons/circle.png"
                                        filterColor: Color.create("#4F46E5")
                                        loadEffect: ImageViewLoadEffect.None
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        verticalAlignment: VerticalAlignment.Fill
                                    }
                                    Label {
                                        visible: backend.activeThreadAccentColor === "#4F46E5"
                                        text: "\u2713"
                                        topMargin: 0
                                        bottomMargin: 0
                                        horizontalAlignment: HorizontalAlignment.Center
                                        verticalAlignment: VerticalAlignment.Center
                                        textStyle { fontSize: FontSize.Small; fontWeight: FontWeight.Bold; color: Color.White }
                                    }
                                }

                                // Swatch 3: #7C3AED
                                Container {
                                    preferredWidth: ui.du(5.0)
                                    preferredHeight: ui.du(5.0)
                                    rightMargin: ui.du(1.2)
                                    layout: DockLayout {}
                                    gestureHandlers: [ TapHandler { onTapped: { backend.setThreadAccentColor(backend.activeThreadId, "#7C3AED"); } } ]
                                    ImageView {
                                        imageSource: "asset:///icons/circle.png"
                                        filterColor: Color.create("#7C3AED")
                                        loadEffect: ImageViewLoadEffect.None
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        verticalAlignment: VerticalAlignment.Fill
                                    }
                                    Label {
                                        visible: backend.activeThreadAccentColor === "#7C3AED"
                                        text: "\u2713"
                                        topMargin: 0
                                        bottomMargin: 0
                                        horizontalAlignment: HorizontalAlignment.Center
                                        verticalAlignment: VerticalAlignment.Center
                                        textStyle { fontSize: FontSize.Small; fontWeight: FontWeight.Bold; color: Color.White }
                                    }
                                }

                                // Swatch 4: #EC4899
                                Container {
                                    preferredWidth: ui.du(5.0)
                                    preferredHeight: ui.du(5.0)
                                    rightMargin: ui.du(1.2)
                                    layout: DockLayout {}
                                    gestureHandlers: [ TapHandler { onTapped: { backend.setThreadAccentColor(backend.activeThreadId, "#EC4899"); } } ]
                                    ImageView {
                                        imageSource: "asset:///icons/circle.png"
                                        filterColor: Color.create("#EC4899")
                                        loadEffect: ImageViewLoadEffect.None
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        verticalAlignment: VerticalAlignment.Fill
                                    }
                                    Label {
                                        visible: backend.activeThreadAccentColor === "#EC4899"
                                        text: "\u2713"
                                        topMargin: 0
                                        bottomMargin: 0
                                        horizontalAlignment: HorizontalAlignment.Center
                                        verticalAlignment: VerticalAlignment.Center
                                        textStyle { fontSize: FontSize.Small; fontWeight: FontWeight.Bold; color: Color.White }
                                    }
                                }

                                // Swatch 5: #E11D48
                                Container {
                                    preferredWidth: ui.du(5.0)
                                    preferredHeight: ui.du(5.0)
                                    rightMargin: ui.du(1.2)
                                    layout: DockLayout {}
                                    gestureHandlers: [ TapHandler { onTapped: { backend.setThreadAccentColor(backend.activeThreadId, "#E11D48"); } } ]
                                    ImageView {
                                        imageSource: "asset:///icons/circle.png"
                                        filterColor: Color.create("#E11D48")
                                        loadEffect: ImageViewLoadEffect.None
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        verticalAlignment: VerticalAlignment.Fill
                                    }
                                    Label {
                                        visible: backend.activeThreadAccentColor === "#E11D48"
                                        text: "\u2713"
                                        topMargin: 0
                                        bottomMargin: 0
                                        horizontalAlignment: HorizontalAlignment.Center
                                        verticalAlignment: VerticalAlignment.Center
                                        textStyle { fontSize: FontSize.Small; fontWeight: FontWeight.Bold; color: Color.White }
                                    }
                                }

                                // Swatch 6: #F97316
                                Container {
                                    preferredWidth: ui.du(5.0)
                                    preferredHeight: ui.du(5.0)
                                    layout: DockLayout {}
                                    gestureHandlers: [ TapHandler { onTapped: { backend.setThreadAccentColor(backend.activeThreadId, "#F97316"); } } ]
                                    ImageView {
                                        imageSource: "asset:///icons/circle.png"
                                        filterColor: Color.create("#F97316")
                                        loadEffect: ImageViewLoadEffect.None
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        verticalAlignment: VerticalAlignment.Fill
                                    }
                                    Label {
                                        visible: backend.activeThreadAccentColor === "#F97316"
                                        text: "\u2713"
                                        topMargin: 0
                                        bottomMargin: 0
                                        horizontalAlignment: HorizontalAlignment.Center
                                        verticalAlignment: VerticalAlignment.Center
                                        textStyle { fontSize: FontSize.Small; fontWeight: FontWeight.Bold; color: Color.White }
                                    }
                                }
                            }

                            // Row 2: 6 Messenger theme swatches
                            Container {
                                topPadding: ui.du(1.0)
                                horizontalAlignment: HorizontalAlignment.Fill
                                layout: StackLayout {
                                    orientation: LayoutOrientation.LeftToRight
                                }

                                // Swatch 7: #F59E0B
                                Container {
                                    preferredWidth: ui.du(5.0)
                                    preferredHeight: ui.du(5.0)
                                    rightMargin: ui.du(1.2)
                                    layout: DockLayout {}
                                    gestureHandlers: [ TapHandler { onTapped: { backend.setThreadAccentColor(backend.activeThreadId, "#F59E0B"); } } ]
                                    ImageView {
                                        imageSource: "asset:///icons/circle.png"
                                        filterColor: Color.create("#F59E0B")
                                        loadEffect: ImageViewLoadEffect.None
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        verticalAlignment: VerticalAlignment.Fill
                                    }
                                    Label {
                                        visible: backend.activeThreadAccentColor === "#F59E0B"
                                        text: "\u2713"
                                        topMargin: 0
                                        bottomMargin: 0
                                        horizontalAlignment: HorizontalAlignment.Center
                                        verticalAlignment: VerticalAlignment.Center
                                        textStyle { fontSize: FontSize.Small; fontWeight: FontWeight.Bold; color: Color.White }
                                    }
                                }

                                // Swatch 8: #10B981
                                Container {
                                    preferredWidth: ui.du(5.0)
                                    preferredHeight: ui.du(5.0)
                                    rightMargin: ui.du(1.2)
                                    layout: DockLayout {}
                                    gestureHandlers: [ TapHandler { onTapped: { backend.setThreadAccentColor(backend.activeThreadId, "#10B981"); } } ]
                                    ImageView {
                                        imageSource: "asset:///icons/circle.png"
                                        filterColor: Color.create("#10B981")
                                        loadEffect: ImageViewLoadEffect.None
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        verticalAlignment: VerticalAlignment.Fill
                                    }
                                    Label {
                                        visible: backend.activeThreadAccentColor === "#10B981"
                                        text: "\u2713"
                                        topMargin: 0
                                        bottomMargin: 0
                                        horizontalAlignment: HorizontalAlignment.Center
                                        verticalAlignment: VerticalAlignment.Center
                                        textStyle { fontSize: FontSize.Small; fontWeight: FontWeight.Bold; color: Color.White }
                                    }
                                }

                                // Swatch 9: #14B8A6
                                Container {
                                    preferredWidth: ui.du(5.0)
                                    preferredHeight: ui.du(5.0)
                                    rightMargin: ui.du(1.2)
                                    layout: DockLayout {}
                                    gestureHandlers: [ TapHandler { onTapped: { backend.setThreadAccentColor(backend.activeThreadId, "#14B8A6"); } } ]
                                    ImageView {
                                        imageSource: "asset:///icons/circle.png"
                                        filterColor: Color.create("#14B8A6")
                                        loadEffect: ImageViewLoadEffect.None
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        verticalAlignment: VerticalAlignment.Fill
                                    }
                                    Label {
                                        visible: backend.activeThreadAccentColor === "#14B8A6"
                                        text: "\u2713"
                                        topMargin: 0
                                        bottomMargin: 0
                                        horizontalAlignment: HorizontalAlignment.Center
                                        verticalAlignment: VerticalAlignment.Center
                                        textStyle { fontSize: FontSize.Small; fontWeight: FontWeight.Bold; color: Color.White }
                                    }
                                }

                                // Swatch 10: #06B6D4
                                Container {
                                    preferredWidth: ui.du(5.0)
                                    preferredHeight: ui.du(5.0)
                                    rightMargin: ui.du(1.2)
                                    layout: DockLayout {}
                                    gestureHandlers: [ TapHandler { onTapped: { backend.setThreadAccentColor(backend.activeThreadId, "#06B6D4"); } } ]
                                    ImageView {
                                        imageSource: "asset:///icons/circle.png"
                                        filterColor: Color.create("#06B6D4")
                                        loadEffect: ImageViewLoadEffect.None
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        verticalAlignment: VerticalAlignment.Fill
                                    }
                                    Label {
                                        visible: backend.activeThreadAccentColor === "#06B6D4"
                                        text: "\u2713"
                                        topMargin: 0
                                        bottomMargin: 0
                                        horizontalAlignment: HorizontalAlignment.Center
                                        verticalAlignment: VerticalAlignment.Center
                                        textStyle { fontSize: FontSize.Small; fontWeight: FontWeight.Bold; color: Color.White }
                                    }
                                }

                                // Swatch 11: #9333EA
                                Container {
                                    preferredWidth: ui.du(5.0)
                                    preferredHeight: ui.du(5.0)
                                    rightMargin: ui.du(1.2)
                                    layout: DockLayout {}
                                    gestureHandlers: [ TapHandler { onTapped: { backend.setThreadAccentColor(backend.activeThreadId, "#9333EA"); } } ]
                                    ImageView {
                                        imageSource: "asset:///icons/circle.png"
                                        filterColor: Color.create("#9333EA")
                                        loadEffect: ImageViewLoadEffect.None
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        verticalAlignment: VerticalAlignment.Fill
                                    }
                                    Label {
                                        visible: backend.activeThreadAccentColor === "#9333EA"
                                        text: "\u2713"
                                        topMargin: 0
                                        bottomMargin: 0
                                        horizontalAlignment: HorizontalAlignment.Center
                                        verticalAlignment: VerticalAlignment.Center
                                        textStyle { fontSize: FontSize.Small; fontWeight: FontWeight.Bold; color: Color.White }
                                    }
                                }

                                // Swatch 12: #475569
                                Container {
                                    preferredWidth: ui.du(5.0)
                                    preferredHeight: ui.du(5.0)
                                    layout: DockLayout {}
                                    gestureHandlers: [ TapHandler { onTapped: { backend.setThreadAccentColor(backend.activeThreadId, "#475569"); } } ]
                                    ImageView {
                                        imageSource: "asset:///icons/circle.png"
                                        filterColor: Color.create("#475569")
                                        loadEffect: ImageViewLoadEffect.None
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        verticalAlignment: VerticalAlignment.Fill
                                    }
                                    Label {
                                        visible: backend.activeThreadAccentColor === "#475569"
                                        text: "\u2713"
                                        topMargin: 0
                                        bottomMargin: 0
                                        horizontalAlignment: HorizontalAlignment.Center
                                        verticalAlignment: VerticalAlignment.Center
                                        textStyle { fontSize: FontSize.Small; fontWeight: FontWeight.Bold; color: Color.White }
                                    }
                                }
                            }
                        }

                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            leftPadding: ui.du(2.4)
                            rightPadding: ui.du(2.4)
                            Container {
                                horizontalAlignment: HorizontalAlignment.Fill
                                preferredHeight: ui.px(1)
                                background: Color.create(threadInfoSheet.hairlineColor)
                            }
                        }

                        // Quick reaction emoji (custom row for emojiStyle preview)
                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                            gestureHandlers: [
                                TapHandler {
                                    onTapped: {
                                        quickEmojiSearchField.text = "";
                                        quickEmojiSheet.populateQuickEmojis("");
                                        quickEmojiSheet.open();
                                    }
                                }
                            ]
                            Container {
                                horizontalAlignment: HorizontalAlignment.Fill
                                leftPadding: ui.du(2.4)
                                rightPadding: ui.du(2.4)
                                topPadding: ui.du(1.4)
                                bottomPadding: ui.du(1.4)
                                layout: StackLayout { orientation: LayoutOrientation.LeftToRight }
                                ImageView {
                                    imageSource: "asset:///icons/ic_react.png"
                                    filterColor: Color.create(threadInfoSheet.iconTone)
                                    loadEffect: ImageViewLoadEffect.None
                                    scalingMethod: ScalingMethod.AspectFit
                                    preferredWidth: ui.du(5.2)
                                    preferredHeight: ui.du(5.2)
                                    rightMargin: ui.du(1.8)
                                    verticalAlignment: VerticalAlignment.Center
                                }
                                Label {
                                    topMargin: 0
                                    bottomMargin: 0
                                    verticalAlignment: VerticalAlignment.Center
                                    layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                                    text: backend.i18n.quickEmojiLabel
                                    textStyle { fontSize: FontSize.Medium; fontWeight: FontWeight.Normal; color: Color.create(threadInfoSheet.fgPrimary) }
                                }
                                Label {
                                    topMargin: 0
                                    bottomMargin: 0
                                    verticalAlignment: VerticalAlignment.Center
                                    text: backend.activeThreadCustomEmoji
                                    textStyle {
                                        base: threadInfoSheet.emojiStyle
                                        fontSize: FontSize.Medium
                                        color: Color.create(threadInfoSheet.fgPrimary)
                                    }
                                }
                                Label {
                                    text: "\u203A"
                                    leftMargin: ui.du(0.8)
                                    verticalAlignment: VerticalAlignment.Center
                                    textStyle { fontSize: FontSize.Large; color: Color.create(backend.secondaryText) }
                                }
                            }
                            Container {
                                horizontalAlignment: HorizontalAlignment.Fill
                                leftPadding: ui.du(2.4)
                                rightPadding: ui.du(2.4)
                                Container {
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    preferredHeight: ui.px(1)
                                    background: Color.create(threadInfoSheet.hairlineColor)
                                }
                            }
                        }

                        SettingsRow {
                            visible: !backend.activeThreadIsGroup
                            iconSource: "asset:///icons/ic_settings.png"
                            title: backend.i18n.setNickname
                            showChevron: true
                            onClicked: {
                                threadInfoSheet.nicknameTargetId = backend.activeThreadId;
                                threadInfoSheet.nicknameTargetName = backend.activeThreadName;
                                nicknameField.text = "";
                                nicknameSheet.open();
                            }
                        }

                        SettingsRow {
                            iconSource: "asset:///icons/ic_image.png"
                            title: backend.i18n.mediaFilesLinks
                            description: backend.activeThreadMediaSummary
                            showChevron: true
                            onClicked: {
                                threadInfoSheet.showSearch = false;
                                threadInfoSheet.openMediaPage();
                            }
                        }

                        SettingsRow {
                            iconSource: "asset:///icons/ic_history.png"
                            title: backend.hasMoreHistory ? backend.i18n.loadOlder : backend.i18n.allHistoryLoaded
                            rowEnabled: !backend.busy && backend.hasMoreHistory
                            showDivider: false
                            onClicked: {
                                threadInfoSheet.close();
                                backend.loadOlderMessages();
                            }
                        }
                    }

                    // ── Section 2: Group Management (group chats only) ───
                    Container {
                        visible: backend.activeThreadIsGroup
                        horizontalAlignment: HorizontalAlignment.Fill

                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            leftPadding: ui.du(2.4)
                            rightPadding: ui.du(2.4)
                            topPadding: ui.du(2.0)
                            layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                            Container {
                                horizontalAlignment: HorizontalAlignment.Fill
                                bottomPadding: ui.du(0.7)
                                layout: StackLayout { orientation: LayoutOrientation.LeftToRight }
                                Label {
                                    text: backend.i18n.groupManagement.toUpperCase()
                                    layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                                    textStyle {
                                        fontSize: FontSize.XSmall
                                        fontWeight: FontWeight.Normal
                                        color: Color.create(backend.secondaryText)
                                    }
                                }
                                Label {
                                    visible: Math.max(backend.activeThreadParticipants.length, backend.activeThreadMemberCount) > 0
                                    text: "" + Math.max(backend.activeThreadParticipants.length, backend.activeThreadMemberCount)
                                    textStyle {
                                        fontSize: FontSize.XSmall
                                        fontWeight: FontWeight.Normal
                                        color: Color.create(backend.secondaryText)
                                    }
                                }
                            }
                            Container {
                                horizontalAlignment: HorizontalAlignment.Fill
                                preferredHeight: ui.px(1)
                                background: Color.create(backend.dividerColor)
                            }
                        }

                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            layout: StackLayout { orientation: LayoutOrientation.TopToBottom }

                            SettingsRow {
                                iconSource: "asset:///icons/ic_info.png"
                                title: backend.i18n.renameGroup
                                showChevron: true
                                onClicked: {
                                    renameField.text = backend.activeThreadName;
                                    renameSheet.open();
                                }
                            }

                            SettingsRow {
                                iconSource: "asset:///icons/ic_camera.png"
                                title: backend.i18n.changeGroupPhoto
                                onClicked: {
                                    groupPhotoPicker.open();
                                }
                            }

                            SettingsRow {
                                iconSource: "asset:///icons/ic_account.png"
                                title: backend.i18n.addMembers
                                showChevron: true
                                onClicked: {
                                    addMembersSearchField.text = "";
                                    backend.searchContacts("");
                                    addMembersSheet.open();
                                }
                            }

                            // Group invite link (custom row for Open button)
                            Container {
                                visible: backend.activeThreadInviteLink.length > 0
                                horizontalAlignment: HorizontalAlignment.Fill
                                layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                                Container {
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    leftPadding: ui.du(2.4)
                                    rightPadding: ui.du(2.4)
                                    topPadding: ui.du(1.4)
                                    bottomPadding: ui.du(1.4)
                                    layout: StackLayout { orientation: LayoutOrientation.LeftToRight }
                                    gestureHandlers: [
                                        TapHandler {
                                            onTapped: {
                                                backend.copyText(backend.activeThreadInviteLink);
                                            }
                                        }
                                    ]
                                    ImageView {
                                        imageSource: "asset:///icons/ic_link.png"
                                        filterColor: Color.create(threadInfoSheet.iconTone)
                                        loadEffect: ImageViewLoadEffect.None
                                        scalingMethod: ScalingMethod.AspectFit
                                        preferredWidth: ui.du(5.2)
                                        preferredHeight: ui.du(5.2)
                                        rightMargin: ui.du(1.8)
                                        verticalAlignment: VerticalAlignment.Center
                                    }
                                    Container {
                                        verticalAlignment: VerticalAlignment.Center
                                        layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                                        Label {
                                            topMargin: 0
                                            bottomMargin: 0
                                            text: backend.i18n.inviteLink
                                            textStyle { fontSize: FontSize.Medium; fontWeight: FontWeight.Normal; color: Color.create(threadInfoSheet.fgPrimary) }
                                        }
                                        Label {
                                            topMargin: ui.du(0.15)
                                            bottomMargin: 0
                                            text: backend.activeThreadInviteLink
                                            multiline: false
                                            textStyle { fontSize: FontSize.XSmall; color: Color.create(threadInfoSheet.fgSecondary) }
                                        }
                                    }
                                    Button {
                                        leftMargin: ui.du(0.8)
                                        text: backend.i18n.openInviteLink
                                        verticalAlignment: VerticalAlignment.Center
                                        focusPolicy: FocusPolicy.None
                                        onClicked: {
                                            backend.openUrl(backend.activeThreadInviteLink);
                                        }
                                    }
                                }
                                Container {
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    leftPadding: ui.du(2.4)
                                    rightPadding: ui.du(2.4)
                                    Container {
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        preferredHeight: ui.px(1)
                                        background: Color.create(threadInfoSheet.hairlineColor)
                                    }
                                }
                            }

                            SettingsRow {
                                iconSource: "asset:///icons/ic_refresh.png"
                                title: backend.i18n.refreshGroupInfo
                                showDivider: backend.activeThreadParticipants.length > 0
                                onClicked: {
                                    backend.refreshActiveThreadInfo();
                                }
                            }

                            Container {
                                visible: backend.activeThreadParticipants.length > 0
                                horizontalAlignment: HorizontalAlignment.Fill
                                leftPadding: ui.du(2.4)
                                rightPadding: ui.du(2.4)
                                layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                            Label {
                                visible: backend.activeThreadParticipants.length > 0
                                topMargin: ui.du(1.2)
                                bottomMargin: ui.du(0.4)
                                text: backend.i18n.membersLabel + " (" + backend.activeThreadParticipants.length + ")"
                                textStyle {
                                    base: SystemDefaults.TextStyles.SmallText
                                    fontWeight: FontWeight.Bold
                                    color: Color.create(threadInfoSheet.fgTertiary)
                                }
                            }

                            ListView {
                                id: membersList
                                visible: backend.activeThreadParticipants.length > 0
                                horizontalAlignment: HorizontalAlignment.Fill
                                preferredHeight: Math.min(ui.du(30.0), ui.du(6.6) * Math.max(1, backend.activeThreadParticipants.length))
                                dataModel: participantsModel
                                function initialFor(nm) {
                                    return threadInfoSheet.memberInitial(nm);
                                }
                                onTriggered: {
                                    var p = participantsModel.data(indexPath);
                                    if (p && p.id && !p.is_self) {
                                        threadInfoSheet.selectedMemberId = "" + p.id;
                                        threadInfoSheet.selectedMemberName = p.name ? ("" + p.name) : "";
                                        threadInfoSheet.selectedMemberAdmin = !!p.is_admin;
                                        memberSheet.open();
                                    }
                                }
                                listItemComponents: [
                                    ListItemComponent {
                                        type: ""
                                        Container {
                                            id: memberRow
                                            horizontalAlignment: HorizontalAlignment.Fill
                                            topPadding: ui.du(0.85)
                                            bottomPadding: ui.du(0.85)
                                            layout: StackLayout { orientation: LayoutOrientation.LeftToRight }

                                            Container {
                                                preferredWidth: ui.du(4.6)
                                                preferredHeight: ui.du(4.6)
                                                rightMargin: ui.du(1.3)
                                                verticalAlignment: VerticalAlignment.Center
                                                layout: DockLayout {}
                                                ImageView {
                                                    imageSource: "asset:///icons/circle.png"
                                                    filterColor: Color.create(backend.lightMode ? "#E5E7EB" : "#282828")
                                                    loadEffect: ImageViewLoadEffect.None
                                                    horizontalAlignment: HorizontalAlignment.Fill
                                                    verticalAlignment: VerticalAlignment.Fill
                                                }
                                                Label {
                                                    text: memberRow.ListItem.view.initialFor(ListItemData.name)
                                                    topMargin: 0
                                                    bottomMargin: 0
                                                    horizontalAlignment: HorizontalAlignment.Center
                                                    verticalAlignment: VerticalAlignment.Center
                                                    textStyle {
                                                        fontSize: FontSize.XSmall
                                                        fontWeight: FontWeight.Bold
                                                        color: Color.create(backend.primaryText)
                                                    }
                                                }
                                            }

                                            Label {
                                                topMargin: 0
                                                bottomMargin: 0
                                                verticalAlignment: VerticalAlignment.Center
                                                layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                                                text: ListItemData.name || ""
                                                textFormat: TextFormat.Plain
                                                textStyle {
                                                    base: SystemDefaults.TextStyles.SubtitleText
                                                    color: Color.create(backend.primaryText)
                                                }
                                            }

                                            Label {
                                                visible: !!ListItemData.is_admin
                                                topMargin: 0
                                                bottomMargin: 0
                                                verticalAlignment: VerticalAlignment.Center
                                                text: backend.i18n.adminBadge
                                                textStyle {
                                                    base: SystemDefaults.TextStyles.SmallText
                                                    color: Color.create("#00A8DF")
                                                }
                                            }
                                        }
                                    }
                                ]
                            }
                            }
                        }
                    }

                    // ── Section 3: Privacy & Support ─────────────────────
                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        leftPadding: ui.du(2.4)
                        rightPadding: ui.du(2.4)
                        topPadding: ui.du(2.0)
                        layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                        Label {
                            text: backend.i18n.privacySupport.toUpperCase()
                            bottomMargin: ui.du(0.7)
                            textStyle {
                                fontSize: FontSize.XSmall
                                fontWeight: FontWeight.Normal
                                color: Color.create(backend.secondaryText)
                            }
                        }
                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            preferredHeight: ui.px(1)
                            background: Color.create(backend.dividerColor)
                        }
                    }

                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        layout: StackLayout { orientation: LayoutOrientation.TopToBottom }

                        SettingsRow {
                            iconSource: backend.activeThreadMuted ? "asset:///icons/ic_mute.png" : "asset:///icons/ic_unmute.png"
                            title: backend.i18n.notificationsLabel
                            badgeText: backend.activeThreadMuted ? backend.i18n.notificationsMuted : backend.i18n.notificationsOn
                            showChevron: true
                            onClicked: {
                                muteSheet.open();
                            }
                        }

                        SettingsRow {
                            iconSource: "asset:///icons/ic_pin.png"
                            title: backend.activeThreadPinned ? backend.i18n.unpin : backend.i18n.pin
                            onClicked: {
                                backend.toggleActiveThreadPinned();
                            }
                        }

                        SettingsRow {
                            iconSource: "asset:///icons/ic_archive.png"
                            title: backend.activeThreadArchived ? backend.i18n.unarchive : backend.i18n.archive
                            onClicked: {
                                backend.toggleActiveThreadArchived();
                            }
                        }

                        SettingsRow {
                            iconSource: "asset:///icons/ic_history.png"
                            title: backend.i18n.disappearingMessages
                            badgeText: backend.activeThreadDisappearingText.length > 0 ? backend.activeThreadDisappearingText : backend.i18n.disappearingOff
                            showChevron: true
                            onClicked: {
                                disappearingSheet.open();
                            }
                        }

                        SettingsRow {
                            iconSource: "asset:///icons/ic_lock.png"
                            title: backend.i18n.e2eeLabel
                            description: backend.activeThreadEncrypted ? (backend.e2eeConnected ? backend.i18n.active : (backend.e2eeStatus.length > 0 ? backend.e2eeStatus : backend.i18n.connectingCall)) : backend.i18n.standardChat
                        }

                        SettingsRow {
                            visible: backend.activeThreadEncrypted
                            iconSource: "asset:///icons/ic_key.png"
                            title: backend.i18n.encryptedHistory
                            description: backend.historyEnrolled ? backend.i18n.unlockedLabel : backend.i18n.tapToUnlockPin
                            showChevron: backend.e2eeConnected && !backend.historyEnrolled
                            onClicked: {
                                if (backend.e2eeConnected && !backend.historyEnrolled) {
                                    threadInfoSheet.close();
                                    threadInfoSheet.unlockPinRequested();
                                }
                            }
                        }

                        SettingsRow {
                            visible: backend.activeThreadEncrypted
                            iconSource: "asset:///icons/ic_refresh.png"
                            title: backend.i18n.reconnectE2eeSession
                            onClicked: {
                                backend.reconnectE2EE();
                                threadInfoSheet.close();
                            }
                        }

                        SettingsRow {
                            visible: backend.activeThreadIsGroup
                            iconSource: "asset:///icons/ic_logout.png"
                            title: backend.i18n.leaveGroup
                            destructive: true
                            onClicked: {
                                leaveGroupDialog.show();
                            }
                        }

                        SettingsRow {
                            iconSource: "asset:///icons/ic_copy.png"
                            title: backend.i18n.exportChat
                            onClicked: {
                                backend.exportActiveThread();
                            }
                        }

                        SettingsRow {
                            visible: backend.activeThreadCanCall
                            iconSource: "asset:///icons/ic_lock.png"
                            title: backend.i18n.restrictUser
                            showChevron: true
                            onClicked: {
                                restrictSheet.open();
                            }
                        }

                        SettingsRow {
                            visible: backend.activeThreadCanCall
                            iconSource: "asset:///icons/ic_lock.png"
                            title: backend.i18n.blockUser
                            destructive: true
                            onClicked: {
                                blockUserDialog.show();
                            }
                        }

                        SettingsRow {
                            iconSource: "asset:///icons/ic_unsend.png"
                            title: backend.i18n.deleteChat
                            destructive: true
                            showDivider: false
                            onClicked: {
                                deleteThreadDialog.show();
                            }
                        }
                    }
                }
            }
        }

        actions: [
            ActionItem {
                title: backend.i18n.search
                imageSource: "asset:///icons/ic_search.png"
                ActionBar.placement: ActionBarPlacement.OnBar
                onTriggered: {
                    threadInfoSheet.showSearch = !threadInfoSheet.showSearch;
                    if (threadInfoSheet.showSearch) {
                        chatSearchField.requestFocus();
                    }
                }
            },
            ActionItem {
                title: backend.i18n.audioCall
                imageSource: "asset:///icons/ic_call.png"
                ActionBar.placement: ActionBarPlacement.Signature
                enabled: backend.activeThreadCanCall && backend.connected && !backend.callActive
                onTriggered: {
                    if (backend.connected && !backend.callActive) {
                        threadInfoSheet.close();
                        backend.startCall();
                    }
                }
            },
            ActionItem {
                title: backend.activeThreadMuted ? backend.i18n.unmute : backend.i18n.mute
                imageSource: backend.activeThreadMuted ? "asset:///icons/ic_mute.png" : "asset:///icons/ic_unmute.png"
                ActionBar.placement: ActionBarPlacement.OnBar
                onTriggered: {
                    muteSheet.open();
                }
            },
            ActionItem {
                title: backend.i18n.profile
                imageSource: "asset:///icons/ic_account.png"
                ActionBar.placement: ActionBarPlacement.InOverflow
                enabled: backend.activeThreadCanCall
                onTriggered: {
                    backend.openActiveThreadProfile();
                }
            }
        ]
        }
    }

    attachedObjects: [
        ComponentDefinition {
            id: threadMediaPageDef
            source: "ThreadMediaPage.qml"
        },
        ArrayDataModel {
            id: participantsModel
        },
        FilePicker {
            id: groupPhotoPicker
            type: FileType.Picture
            defaultType: FileType.Picture
            title: backend.i18n.changeGroupPhoto
            onFileSelected: {
                if (selectedFiles.length > 0) {
                    backend.setActiveThreadImage(selectedFiles[0]);
                }
            }
        },
        SystemDialog {
            id: leaveGroupDialog
            title: backend.i18n.leaveGroup
            body: backend.i18n.leaveGroupConfirm
            confirmButton.label: backend.i18n.leaveGroup
            cancelButton.label: backend.i18n.cancel
            onFinished: {
                if (result == SystemUiResult.ConfirmButtonSelection) {
                    backend.leaveActiveGroup();
                    threadInfoSheet.close();
                }
            }
        },
        SystemDialog {
            id: blockUserDialog
            title: backend.i18n.blockUser
            body: backend.i18n.blockConfirm
            confirmButton.label: backend.i18n.blockUser
            cancelButton.label: backend.i18n.cancel
            onFinished: {
                if (result == SystemUiResult.ConfirmButtonSelection) {
                    backend.blockUser(backend.activeThreadId, true);
                }
            }
        },
        SystemDialog {
            id: deleteThreadDialog
            title: backend.i18n.deleteChat
            body: backend.i18n.deleteChatConfirm
            confirmButton.label: backend.i18n.deleteLabel
            cancelButton.label: backend.i18n.cancel
            onFinished: {
                if (result == SystemUiResult.ConfirmButtonSelection) {
                    backend.deleteThread(backend.activeThreadId);
                    threadInfoSheet.close();
                }
            }
        },
        Sheet {
            id: muteSheet
            Page {
                titleBar: TitleBar {
                    title: backend.i18n.notificationsLabel
                    dismissAction: ActionItem {
                        title: backend.i18n.cancel
                        onTriggered: { muteSheet.close(); }
                    }
                }
                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                    background: Color.create(backend.pageBg)

                    ScrollView {
                        horizontalAlignment: HorizontalAlignment.Fill
                        verticalAlignment: VerticalAlignment.Fill
                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            StandardListItem {
                                visible: backend.activeThreadMuted
                                title: backend.i18n.unmuteChat
                                gestureHandlers: [ TapHandler { onTapped: { backend.muteActiveThread(0); muteSheet.close(); } } ]
                            }
                            StandardListItem {
                                title: backend.i18n.mute15m
                                gestureHandlers: [ TapHandler { onTapped: { backend.muteActiveThread(15); muteSheet.close(); } } ]
                            }
                            StandardListItem {
                                title: backend.i18n.mute1h
                                gestureHandlers: [ TapHandler { onTapped: { backend.muteActiveThread(60); muteSheet.close(); } } ]
                            }
                            StandardListItem {
                                title: backend.i18n.mute8h
                                gestureHandlers: [ TapHandler { onTapped: { backend.muteActiveThread(480); muteSheet.close(); } } ]
                            }
                            StandardListItem {
                                title: backend.i18n.mute24h
                                gestureHandlers: [ TapHandler { onTapped: { backend.muteActiveThread(1440); muteSheet.close(); } } ]
                            }
                            StandardListItem {
                                title: backend.i18n.muteForever
                                gestureHandlers: [ TapHandler { onTapped: { backend.muteActiveThread(-1); muteSheet.close(); } } ]
                            }
                        }
                    }
                }
            }
        },
        Sheet {
            id: renameSheet
            onOpened: { renameField.requestFocus(); }
            Page {
                titleBar: TitleBar {
                    title: backend.i18n.renameGroup
                    dismissAction: ActionItem {
                        title: backend.i18n.cancel
                        onTriggered: { renameSheet.close(); }
                    }
                    acceptAction: ActionItem {
                        title: backend.i18n.save
                        enabled: renameField.text.trim().length > 0
                        onTriggered: {
                            backend.renameActiveThread(renameField.text);
                            renameSheet.close();
                        }
                    }
                }
                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                    background: Color.create(backend.pageBg)
                    leftPadding: ui.du(2.0)
                    rightPadding: ui.du(2.0)
                    topPadding: ui.du(2.0)
                    TextField {
                        id: renameField
                        hintText: backend.i18n.groupNameHint
                    }
                }
            }
        },
        Sheet {
            id: memberSheet
            Page {
                titleBar: TitleBar {
                    title: threadInfoSheet.selectedMemberName
                    dismissAction: ActionItem {
                        title: backend.i18n.close
                        onTriggered: { memberSheet.close(); }
                    }
                }
                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                    background: Color.create(backend.pageBg)
                    StandardListItem {
                        title: backend.i18n.setNickname
                        gestureHandlers: [
                            TapHandler {
                                onTapped: {
                                    threadInfoSheet.nicknameTargetId = threadInfoSheet.selectedMemberId;
                                    threadInfoSheet.nicknameTargetName = threadInfoSheet.selectedMemberName;
                                    nicknameField.text = "";
                                    memberSheet.close();
                                    nicknameSheet.open();
                                }
                            }
                        ]
                    }
                    StandardListItem {
                        title: threadInfoSheet.selectedMemberAdmin ? backend.i18n.removeAdmin : backend.i18n.makeAdmin
                        gestureHandlers: [
                            TapHandler {
                                onTapped: {
                                    backend.setActiveThreadAdmin(threadInfoSheet.selectedMemberId, !threadInfoSheet.selectedMemberAdmin);
                                    memberSheet.close();
                                }
                            }
                        ]
                    }
                    StandardListItem {
                        title: backend.i18n.removeMember
                        gestureHandlers: [
                            TapHandler {
                                onTapped: {
                                    backend.removeActiveThreadParticipant(threadInfoSheet.selectedMemberId);
                                    memberSheet.close();
                                }
                            }
                        ]
                    }
                }
            }
        },
        Sheet {
            id: addMembersSheet
            onOpened: { addMembersSearchField.requestFocus(); }
            Page {
                titleBar: TitleBar {
                    title: backend.i18n.addMembers
                    dismissAction: ActionItem {
                        title: backend.i18n.cancel
                        onTriggered: { addMembersSheet.close(); }
                    }
                }
                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                    background: Color.create(backend.pageBg)
                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        background: Color.create(backend.surfaceBg)
                        leftPadding: ui.du(1.6)
                        rightPadding: ui.du(1.6)
                        topPadding: ui.du(1.0)
                        bottomPadding: ui.du(1.0)
                        TextField {
                            id: addMembersSearchField
                            hintText: backend.i18n.searchHint
                            onTextChanging: {
                                backend.searchContacts(text);
                            }
                        }
                    }
                    ListView {
                        dataModel: backend.contactsModel
                        scrollRole: ScrollRole.Main
                        layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                        onTriggered: {
                            var c = backend.contactsModel.data(indexPath);
                            if (c && c.id) {
                                backend.addActiveThreadParticipants(["" + c.id]);
                                addMembersSheet.close();
                            }
                        }
                        listItemComponents: [
                            ListItemComponent {
                                type: ""
                                StandardListItem {
                                    title: ListItemData.name || ""
                                }
                            }
                        ]
                    }
                }
            }
        },
        Sheet {
            id: quickEmojiSheet
            property variant allEmojiCatalog: [
                [0x1F44D, "thumbs up like ok yes dong y thich"],
                [0x2764,  "red heart love tim yeu"],
                [0x1F602, "joy laugh tears haha cuoi lol"],
                [0x1F62E, "open mouth wow surprised ngac nhien"],
                [0x1F622, "cry sad tear khoc buon"],
                [0x1F525, "fire hot lit flame lua chay"],
                [0x1F600, "grinning smile happy cuoi vui"],
                [0x1F603, "smiley happy cuoi vui"],
                [0x1F604, "smile grin happy cuoi"],
                [0x1F601, "beaming grin teeth cuoi nhe rang"],
                [0x1F606, "laughing xd haha cuoi"],
                [0x1F605, "sweat smile nervous cuoi guong"],
                [0x1F923, "rofl rolling laugh haha cuoi lan"],
                [0x1F642, "slightly smiling cuoi nhe"],
                [0x1F609, "wink nhay mat"],
                [0x1F60A, "blush smile cuoi ngai"],
                [0x1F607, "angel halo thien than"],
                [0x1F970, "smiling hearts love yeu thuong"],
                [0x1F60D, "heart eyes love me man"],
                [0x1F929, "star struck amazed mat sao"],
                [0x1F618, "kiss blowing hon"],
                [0x1F60B, "yum delicious ngon them"],
                [0x1F61C, "wink tongue silly le luoi"],
                [0x1F92A, "zany crazy dien khung"],
                [0x1F917, "hug om"],
                [0x1F92D, "hand over mouth giggle che mieng cuoi"],
                [0x1F914, "thinking hmm suy nghi"],
                [0x1F610, "neutral meh binh thuong"],
                [0x1F60F, "smirk cuoi deu"],
                [0x1F612, "unamused chan"],
                [0x1F644, "eye roll liec mat"],
                [0x1F60C, "relieved nhe nhom"],
                [0x1F614, "pensive sad buon"],
                [0x1F634, "sleeping zzz ngu"],
                [0x1F973, "party celebrate chuc mung tiec"],
                [0x1F60E, "sunglasses cool ngau kinh ram"],
                [0x1F97A, "pleading puppy eyes nan ni"],
                [0x1F62D, "loudly crying sob khoc to"],
                [0x1F621, "angry mad rage gian tuc"],
                [0x1FAE0, "melting face tan chay"],
                [0x1FAE1, "saluting face chao co"],
                [0x1FAE2, "open eyes hand over mouth soc"],
                [0x1FAE3, "peeking eye nhin trom"],
                [0x1FAE4, "diagonal mouth phan van"],
                [0x1FAE5, "dotted line invisible tang hinh"],
                [0x1FAE8, "shaking face rung lac"],
                [0x1FAE9, "bags under eyes tired met moi"],
                [0x1F972, "smiling tear cuoi ra nuoc mat"],
                [0x1F978, "disguised face cai trang"],
                [0x1F928, "raised eyebrow nghi ngo"],
                [0x1F631, "scream fear so hai"],
                [0x1F624, "triumph huff gian doi"],
                [0x1F92C, "cursing angry chui tuc"],
                [0x1F92E, "vomiting sick non"],
                [0x1F922, "nauseated sick buon non"],
                [0x1F975, "hot face nong"],
                [0x1F976, "cold face lanh"],
                [0x1F974, "woozy drunk say"],
                [0x1F608, "smiling imp devil ac quy"],
                [0x1F47B, "ghost boo ma"],
                [0x1F921, "clown chu he"],
                [0x1F9E1, "orange heart tim cam"],
                [0x1F49B, "yellow heart tim vang"],
                [0x1F49A, "green heart tim xanh la"],
                [0x1F499, "blue heart tim xanh duong"],
                [0x1F49C, "purple heart tim tim"],
                [0x1F5A4, "black heart tim den"],
                [0x1F494, "broken heart tan vo"],
                [0x1F495, "two hearts hai tim"],
                [0x1F496, "sparkling heart tim lap lanh"],
                [0x1F498, "cupid arrow heart mui ten tinh yeu"],
                [0x1F48B, "kiss mark lips dau hon moi"],
                [0x1FAF6, "heart hands tay trai tim"],
                [0x1F44E, "thumbs down dislike khong thich"],
                [0x1F44C, "ok hand duoc"],
                [0x1F90C, "pinched fingers tay y"],
                [0x270C,  "victory peace hai ngon"],
                [0x1F91E, "crossed fingers luck may man"],
                [0x1F919, "call me shaka goi cho toi"],
                [0x1F44B, "wave hello hi bye vay tay chao"],
                [0x1F44F, "clap applause vo tay"],
                [0x1F64C, "raised hands hooray hoan ho"],
                [0x1F64F, "pray please thanks cam on cau nguyen"],
                [0x1F91D, "handshake deal bat tay"],
                [0x1F4AA, "muscle strong flex co bap manh me"],
                [0x1F979, "holding back tears cam dong"],
                [0x1F92F, "exploding head mind blown no nao"],
                [0x1FA77, "pink heart tim hong"],
                [0x1FA75, "light blue heart tim xanh nhat"],
                [0x1FA76, "grey heart tim xam"],
                [0x1F90D, "white heart tim trang"],
                [0x1F90E, "brown heart tim nau"],
                [0x1FAF0, "hand index thumb finger heart ban tim"],
                [0x1FAF1, "rightwards hand tay phai"],
                [0x1FAF2, "leftwards hand tay trai"],
                [0x1FAF5, "pointing at viewer chi tay"],
                [0x1FAF7, "leftwards pushing hand day trai"],
                [0x1FAF8, "rightwards pushing hand day phai"],
                [0x1F918, "rock on metal"],
                [0x1F91C, "right fist dam phai"],
                [0x1F91B, "left fist dam trai"],
                [0x1F90F, "pinching hand nho xiu"],
                [0x1F91F, "love you gesture yeu"],
                [0x1F436, "dog puppy cho cun"],
                [0x1F431, "cat kitty meo"],
                [0x1F42D, "mouse chuot"],
                [0x1F430, "rabbit bunny tho"],
                [0x1F98A, "fox cao"],
                [0x1F43B, "bear gau"],
                [0x1F43C, "panda gau truc"],
                [0x1F428, "koala gau tui"],
                [0x1F42F, "tiger ho cop"],
                [0x1F981, "lion su tu"],
                [0x1F437, "pig lon heo"],
                [0x1F438, "frog ech"],
                [0x1F435, "monkey khi"],
                [0x1F425, "chick bird ga con"],
                [0x1F98B, "butterfly buom"],
                [0x1F338, "cherry blossom flower hoa anh dao"],
                [0x1F339, "rose flower hoa hong"],
                [0x1F33B, "sunflower hoa huong duong"],
                [0x1F340, "four leaf clover luck co bon la"],
                [0x2B50,  "star ngoi sao"],
                [0x1F319, "crescent moon mat trang"],
                [0x1FABC, "jellyfish sua bien"],
                [0x1FABD, "wing canh"],
                [0x1FABB, "hyacinth flower hoa"],
                [0x1FAB7, "lotus flower hoa sen"],
                [0x1FABE, "khanda"],
                [0x1FABF, "goose ngong"],
                [0x1FACE, "moose nai"],
                [0x1FACF, "donkey lua"],
                [0x1FAB8, "coral san ho"],
                [0x1F408, "cat meo"],
                [0x1F415, "dog cho"],
                [0x1F99C, "parrot vet"],
                [0x1F422, "turtle rua"],
                [0x1F433, "whale ca voi"],
                [0x1F308, "rainbow cau vong"],
                [0x2600,  "sun sunny mat troi nang"],
                [0x26A1,  "lightning zap bolt set dien"],
                [0x1F34E, "apple tao"],
                [0x1F353, "strawberry dau tay"],
                [0x1F352, "cherries cherry anh dao"],
                [0x1F351, "peach dao"],
                [0x1F349, "watermelon dua hau"],
                [0x1F34A, "orange tangerine cam quyt"],
                [0x1F34B, "lemon chanh"],
                [0x1F355, "pizza"],
                [0x1F354, "burger hamburger"],
                [0x1F35F, "fries khoai tay chien"],
                [0x1F35C, "ramen noodles pho mi"],
                [0x1F363, "sushi"],
                [0x1F370, "cake banh ngot"],
                [0x1F382, "birthday cake banh sinh nhat"],
                [0x1F36B, "chocolate socola"],
                [0x1F36D, "lollipop keo mut"],
                [0x2615,  "coffee tea cafe ca phe"],
                [0x1F9CB, "bubble tea boba tra sua"],
                [0x1F37A, "beer bia"],
                [0x1F377, "wine ruou vang"],
                [0x1F942, "clinking glasses cheers nang ly"],
                [0x1FADA, "ginger gung"],
                [0x1FADB, "pea pod dau"],
                [0x1FADC, "root vegetable cu"],
                [0x1FAD8, "beans hat dau"],
                [0x1FAD9, "jar lo"],
                [0x1FAD7, "pouring liquid rot nuoc"],
                [0x1F950, "croissant banh sung bo"],
                [0x1F95E, "pancakes banh kep"],
                [0x1F957, "salad rau"],
                [0x1F32E, "taco"],
                [0x1F35D, "spaghetti pasta mi y"],
                [0x1F366, "ice cream kem"],
                [0x1F369, "donut banh vong"],
                [0x1F36A, "cookie banh quy"],
                [0x1F964, "cup straw nuoc uong"],
                [0x1F375, "teacup green tea tra xanh"],
                [0x2728,  "sparkles magic lap lanh"],
                [0x1F389, "party popper tada chuc mung"],
                [0x1F38A, "confetti ball phao giay"],
                [0x1F388, "balloon bong bay"],
                [0x1F381, "gift present qua tang"],
                [0x1F3C6, "trophy win cup vo dich"],
                [0x26BD,  "soccer football bong da"],
                [0x1F3C0, "basketball bong ro"],
                [0x1F3AE, "game controller choi game"],
                [0x1F3B5, "music note nhac"],
                [0x1F3B6, "music notes am nhac"],
                [0x1F3A4, "microphone karaoke mic hat"],
                [0x1F4F7, "camera photo may anh"],
                [0x1F4F1, "phone mobile dien thoai"],
                [0x1F4BB, "laptop computer may tinh"],
                [0x1F4A1, "bulb idea y tuong den"],
                [0x1F4B0, "money bag rich tien"],
                [0x1F4AF, "100 hundred perfect diem muoi"],
                [0x2705,  "check mark done dung xong"],
                [0x274C,  "cross mark no sai xoa"],
                [0x1F4A4, "zzz sleep ngu"],
                [0x1F4A5, "boom collision no"],
                [0x1F4A2, "anger symbol tuc gian"],
                [0x1F4AC, "speech balloon chat tin nhan"],
                [0x1F440, "eyes look nhin"],
                [0x1F480, "skull dead dau lau"],
                [0x1F4A9, "poop shit cut"],
                [0x1FADF, "splatter vet ban"],
                [0x1FAA9, "mirror ball disco"],
                [0x1FA87, "maracas"],
                [0x1FA88, "flute sao"],
                [0x1FA89, "harp dan hac"],
                [0x1FAAC, "hamsa"],
                [0x1F680, "rocket launch ten lua"],
                [0x1F451, "crown king queen vuong mien"],
                [0x1F48E, "gem diamond kim cuong"],
                [0x1F3AF, "bullseye target muc tieu"],
                [0x1F3B2, "dice xuc xac"],
                [0x1F3B8, "guitar dan"],
                [0x1F3AC, "clapper movie phim"],
                [0x1F514, "bell notification chuong"],
                [0x1F4CC, "pushpin pin ghim"],
                [0x1F441, "eye mat"],
                [0x1F916, "robot bot"],
                [0x1F47D, "alien nguoi ngoai hanh tinh"]
            ]

            function cpToEmoji(cp) {
                if (cp <= 0xFFFF) {
                    return String.fromCharCode(cp);
                }
                var u = cp - 0x10000;
                return String.fromCharCode(0xD800 + (u >> 10), 0xDC00 + (u & 0x3FF));
            }

            function foldEmojiQuery(s) {
                if (!s) return "";
                return ("" + s).toLowerCase()
                    .replace(/[\u00E0\u00E1\u1EA1\u1EA3\u00E3\u00E2\u1EA7\u1EA5\u1EAD\u1EA9\u1EAB\u0103\u1EB1\u1EAF\u1EB7\u1EB3\u1EB5]/g, "a")
                    .replace(/[\u00E8\u00E9\u1EB9\u1EBB\u1EBD\u00EA\u1EC1\u1EBF\u1EC7\u1EC3\u1EC5]/g, "e")
                    .replace(/[\u00EC\u00ED\u1ECB\u1EC9\u0129]/g, "i")
                    .replace(/[\u00F2\u00F3\u1ECD\u1ECF\u00F5\u00F4\u1ED3\u1ED1\u1ED9\u1ED5\u1ED7\u01A1\u1EDD\u1EDB\u1EE3\u1EDF\u1EE1]/g, "o")
                    .replace(/[\u00F9\u00FA\u1EE5\u1EE7\u0169\u01B0\u1EEB\u1EE9\u1EF1\u1EED\u1EEF]/g, "u")
                    .replace(/[\u1EF3\u00FD\u1EF5\u1EF7\u1EF9]/g, "y")
                    .replace(/\u0111/g, "d")
                    .trim();
            }

            function populateQuickEmojis(query) {
                var q = quickEmojiSheet.foldEmojiQuery(query);
                var raw = (query ? ("" + query).trim() : "");
                var cat = quickEmojiSheet.allEmojiCatalog;
                var items = [];
                for (var i = 0; i < cat.length; ++i) {
                    var cp = cat[i][0];
                    var kw = cat[i][1];
                    var ch = quickEmojiSheet.cpToEmoji(cp);
                    if (q.length === 0 || kw.indexOf(q) >= 0 || (raw.length > 0 && ch.indexOf(raw) >= 0)) {
                        items.push({
                            hex: cp.toString(16),
                            ch: ch
                        });
                    }
                }
                quickEmojiModel.clear();
                quickEmojiModel.append(items);
            }

            attachedObjects: [
                ArrayDataModel {
                    id: quickEmojiModel
                }
            ]

            Page {
                titleBar: TitleBar {
                    title: backend.i18n.quickEmojiLabel
                    dismissAction: ActionItem {
                        title: backend.i18n.cancel
                        onTriggered: { quickEmojiSheet.close(); }
                    }
                    acceptAction: ActionItem {
                        title: backend.i18n.save
                        onTriggered: {
                            var typed = quickEmojiSearchField.text.trim();
                            if (typed.length > 0) {
                                if (quickEmojiModel.size() > 0 && /^[a-zA-Z0-9\s]+$/.test(typed)) {
                                    var first = quickEmojiModel.data([0]);
                                    if (first && first.ch) {
                                        backend.setThreadQuickEmoji(first.ch);
                                    }
                                } else {
                                    backend.setThreadQuickEmoji(typed);
                                }
                            }
                            quickEmojiSheet.close();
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
                        leftPadding: ui.du(1.6)
                        rightPadding: ui.du(1.6)
                        topPadding: ui.du(1.2)
                        bottomPadding: ui.du(1.0)
                        background: Color.create(backend.surfaceBg)
                        TextField {
                            id: quickEmojiSearchField
                            hintText: backend.i18n.searchEmoji
                            input.submitKey: SubmitKey.Search
                            textStyle { base: threadInfoSheet.emojiStyle }
                            onTextChanging: {
                                quickEmojiSheet.populateQuickEmojis(text);
                            }
                        }
                    }

                    ListView {
                        layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                        horizontalAlignment: HorizontalAlignment.Fill
                        scrollRole: ScrollRole.Main
                        dataModel: quickEmojiModel
                        layout: GridListLayout {
                            columnCount: 6
                            cellAspectRatio: 1.0
                            horizontalCellSpacing: ui.du(0.4)
                            verticalCellSpacing: ui.du(0.4)
                        }
                        onTriggered: {
                            var item = quickEmojiModel.data(indexPath);
                            if (item && item.ch) {
                                backend.setThreadQuickEmoji(item.ch);
                                quickEmojiSheet.close();
                            }
                        }
                        listItemComponents: [
                            ListItemComponent {
                                type: ""
                                Container {
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    verticalAlignment: VerticalAlignment.Fill
                                    layout: DockLayout {}
                                    ImageView {
                                        imageSource: "asset:///emoji/" + ListItemData.hex + ".png"
                                        loadEffect: ImageViewLoadEffect.None
                                        scalingMethod: ScalingMethod.AspectFit
                                        preferredWidth: ui.du(5.4)
                                        preferredHeight: ui.du(5.4)
                                        horizontalAlignment: HorizontalAlignment.Center
                                        verticalAlignment: VerticalAlignment.Center
                                    }
                                }
                            }
                        ]
                    }
                }
            }
        },
        Sheet {
            id: nicknameSheet
            onOpened: { nicknameField.requestFocus(); }
            Page {
                titleBar: TitleBar {
                    title: threadInfoSheet.nicknameTargetName.length > 0 ? threadInfoSheet.nicknameTargetName : backend.i18n.setNickname
                    dismissAction: ActionItem {
                        title: backend.i18n.cancel
                        onTriggered: { nicknameSheet.close(); }
                    }
                    acceptAction: ActionItem {
                        title: backend.i18n.save
                        onTriggered: {
                            backend.setThreadNickname(threadInfoSheet.nicknameTargetId, nicknameField.text);
                            nicknameSheet.close();
                        }
                    }
                }
                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                    background: Color.create(backend.pageBg)
                    leftPadding: ui.du(2.0)
                    rightPadding: ui.du(2.0)
                    topPadding: ui.du(2.0)
                    TextField {
                        id: nicknameField
                        hintText: backend.i18n.nicknameHint
                        input {
                            submitKey: SubmitKey.Done
                            onSubmitted: {
                                backend.setThreadNickname(threadInfoSheet.nicknameTargetId, nicknameField.text);
                                nicknameSheet.close();
                            }
                        }
                    }
                }
            }
        },
        Sheet {
            id: disappearingSheet
            Page {
                titleBar: TitleBar {
                    title: backend.i18n.disappearingMessages
                    dismissAction: ActionItem {
                        title: backend.i18n.cancel
                        onTriggered: { disappearingSheet.close(); }
                    }
                }
                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                    background: Color.create(backend.pageBg)
                    StandardListItem {
                        title: backend.i18n.disappearingOff
                        gestureHandlers: [ TapHandler { onTapped: { backend.setThreadDisappearing(0); disappearingSheet.close(); } } ]
                    }
                    StandardListItem {
                        title: backend.i18n.disappearing24h
                        gestureHandlers: [ TapHandler { onTapped: { backend.setThreadDisappearing(86400); disappearingSheet.close(); } } ]
                    }
                    StandardListItem {
                        title: backend.i18n.disappearing7d
                        gestureHandlers: [ TapHandler { onTapped: { backend.setThreadDisappearing(604800); disappearingSheet.close(); } } ]
                    }
                }
            }
        },
        Sheet {
            id: restrictSheet
            Page {
                titleBar: TitleBar {
                    title: backend.i18n.restrictUser
                    dismissAction: ActionItem {
                        title: backend.i18n.cancel
                        onTriggered: { restrictSheet.close(); }
                    }
                }
                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                    background: Color.create(backend.pageBg)
                    StandardListItem {
                        title: backend.i18n.restrictUser
                        gestureHandlers: [ TapHandler { onTapped: { backend.setActiveThreadRestricted(true); restrictSheet.close(); } } ]
                    }
                    StandardListItem {
                        title: backend.i18n.unrestrictUser
                        gestureHandlers: [ TapHandler { onTapped: { backend.setActiveThreadRestricted(false); restrictSheet.close(); } } ]
                    }
                }
            }
        }
    ]
}
