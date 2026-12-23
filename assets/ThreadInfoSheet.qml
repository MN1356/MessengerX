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
                                        quickEmojiField.text = backend.activeThreadCustomEmoji;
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
                            if (quickEmojiField.text.trim().length > 0) {
                                backend.setThreadQuickEmoji(quickEmojiField.text.trim());
                            }
                            quickEmojiSheet.close();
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
                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        bottomPadding: ui.du(1.6)
                        layout: StackLayout { orientation: LayoutOrientation.LeftToRight }
                        ReactEmojiBtn {
                            emoji: "\uD83D\uDC4D"
                            layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                            onPicked: { backend.setThreadQuickEmoji(emoji); quickEmojiSheet.close(); }
                        }
                        ReactEmojiBtn {
                            emoji: "\u2764\uFE0F"
                            layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                            onPicked: { backend.setThreadQuickEmoji(emoji); quickEmojiSheet.close(); }
                        }
                        ReactEmojiBtn {
                            emoji: "\uD83D\uDE02"
                            layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                            onPicked: { backend.setThreadQuickEmoji(emoji); quickEmojiSheet.close(); }
                        }
                        ReactEmojiBtn {
                            emoji: "\uD83D\uDE2E"
                            layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                            onPicked: { backend.setThreadQuickEmoji(emoji); quickEmojiSheet.close(); }
                        }
                        ReactEmojiBtn {
                            emoji: "\uD83D\uDE22"
                            layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                            onPicked: { backend.setThreadQuickEmoji(emoji); quickEmojiSheet.close(); }
                        }
                        ReactEmojiBtn {
                            emoji: "\uD83D\uDD25"
                            layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                            onPicked: { backend.setThreadQuickEmoji(emoji); quickEmojiSheet.close(); }
                        }
                    }
                    TextField {
                        id: quickEmojiField
                        hintText: backend.i18n.quickEmojiLabel
                        textStyle { base: threadInfoSheet.emojiStyle }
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
