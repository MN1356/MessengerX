import bb.cascades 1.4
import bb.cascades.pickers 1.0
import bb.system 1.2

Sheet {
    id: threadInfoSheet
    property variant emojiStyle
    property real z: (backend.deviceModel.indexOf("Passport") >= 0 ? 1.16 : 1.0)
    property string fgPrimary: backend.lightMode ? "#111111" : "#F0F0F0"
    property string fgSecondary: backend.lightMode ? "#5E5E5E" : "#969696"
    property string fgTertiary: backend.lightMode ? "#828282" : "#7D7D7D"
    property string hairlineColor: backend.lightMode ? "#E6E6E6" : "#242424"
    property string iconTone: backend.lightMode ? "#4F4F4F" : "#D4D4D4"
    property string surfaceCircle: backend.lightMode ? "#EFEFEF" : "#262626"
    property string accentInfo: backend.lightMode ? "#087099" : "#00A8DF"

    property bool showSearch: false
    property bool showMedia: false
    property string mediaTab: "photos"
    property int sharedCount: 0
    property int searchCount: 0
    property string selectedMemberId: ""
    property string selectedMemberName: ""
    property bool selectedMemberAdmin: false

    signal unlockPinRequested()
    signal openImageRequested(string url)
    signal jumpToMessageRequested(string messageId)

    onCreationCompleted: {
        backend.activeThreadChanged.connect(threadInfoSheet.syncParticipants);
        threadInfoSheet.syncParticipants();
    }

    function syncParticipants() {
        participantsModel.clear();
        var list = backend.activeThreadParticipants;
        for (var i = 0; i < list.length; ++i) {
            participantsModel.append(list[i]);
        }
    }

    function loadShared(cat) {
        threadInfoSheet.mediaTab = cat;
        sharedModel.clear();
        var items = backend.activeThreadSharedItems(cat);
        for (var i = 0; i < items.length; ++i) {
            sharedModel.append(items[i]);
        }
        threadInfoSheet.sharedCount = items.length;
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
        threadInfoSheet.destroy();
    }

    Page {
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
                    bottomPadding: ui.du(3.2 * threadInfoSheet.z)

                    // ── Profile Identity Block + 4 Quick Actions ─────────
                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        leftPadding: ui.du(2.4 * threadInfoSheet.z)
                        rightPadding: ui.du(2.4 * threadInfoSheet.z)
                        topPadding: ui.du(2.4 * threadInfoSheet.z)
                        bottomPadding: ui.du(2.0 * threadInfoSheet.z)

                        // Avatar
                        Container {
                            horizontalAlignment: HorizontalAlignment.Center
                            preferredWidth: ui.du(13.0 * threadInfoSheet.z)
                            preferredHeight: ui.du(13.0 * threadInfoSheet.z)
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
                                        fontSize: FontSize.XXLarge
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
                                preferredWidth: ui.du(13.0 * threadInfoSheet.z)
                                preferredHeight: ui.du(13.0 * threadInfoSheet.z)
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
                                preferredWidth: ui.du(3.2 * threadInfoSheet.z)
                                preferredHeight: ui.du(3.2 * threadInfoSheet.z)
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
                                    preferredWidth: ui.du(2.2 * threadInfoSheet.z)
                                    preferredHeight: ui.du(2.2 * threadInfoSheet.z)
                                    horizontalAlignment: HorizontalAlignment.Center
                                    verticalAlignment: VerticalAlignment.Center
                                }
                            }
                        }

                        // Name + E2EE lock mark
                        Container {
                            topPadding: ui.du(1.3 * threadInfoSheet.z)
                            horizontalAlignment: HorizontalAlignment.Center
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
                                    base: threadInfoSheet.emojiStyle
                                    fontSize: FontSize.XLarge
                                    fontWeight: FontWeight.Bold
                                    color: Color.create(threadInfoSheet.fgPrimary)
                                    textAlign: TextAlign.Center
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
                                    preferredWidth: ui.du(2.2 * threadInfoSheet.z)
                                    preferredHeight: ui.du(2.2 * threadInfoSheet.z)
                                }
                            }
                        }

                        // Activity Status Subtitle
                        Label {
                            visible: backend.activeThreadStatusText.length > 0
                            topMargin: ui.du(0.25)
                            bottomMargin: 0
                            horizontalAlignment: HorizontalAlignment.Center
                            text: backend.activeThreadStatusText
                            textStyle {
                                base: SystemDefaults.TextStyles.SmallText
                                color: Color.create(backend.activeThreadOnline ? "#22C55E" : threadInfoSheet.fgSecondary)
                            }
                        }

                        // 4 Circular Quick Actions (Audio, Profile, Mute, Search)
                        Container {
                            topPadding: ui.du(2.0 * threadInfoSheet.z)
                            horizontalAlignment: HorizontalAlignment.Fill
                            layout: StackLayout {
                                orientation: LayoutOrientation.LeftToRight
                            }

                            // 1. Audio Call
                            Container {
                                visible: backend.activeThreadCanCall
                                layoutProperties: StackLayoutProperties {
                                    spaceQuota: 1
                                }
                                opacity: (backend.connected && !backend.callActive) ? 1.0 : 0.4
                                gestureHandlers: [
                                    TapHandler {
                                        onTapped: {
                                            if (backend.connected && !backend.callActive) {
                                                threadInfoSheet.close();
                                                backend.startCall();
                                            }
                                        }
                                    }
                                ]
                                Container {
                                    horizontalAlignment: HorizontalAlignment.Center
                                    preferredWidth: ui.du(7.8 * threadInfoSheet.z)
                                    preferredHeight: ui.du(7.8 * threadInfoSheet.z)
                                    layout: DockLayout {
                                    }
                                    ImageView {
                                        imageSource: "asset:///icons/circle.png"
                                        filterColor: Color.create(threadInfoSheet.surfaceCircle)
                                        loadEffect: ImageViewLoadEffect.None
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        verticalAlignment: VerticalAlignment.Fill
                                    }
                                    ImageView {
                                        imageSource: "asset:///icons/ic_call.png"
                                        filterColor: Color.create(threadInfoSheet.fgPrimary)
                                        loadEffect: ImageViewLoadEffect.None
                                        preferredWidth: ui.du(3.8 * threadInfoSheet.z)
                                        preferredHeight: ui.du(3.8 * threadInfoSheet.z)
                                        horizontalAlignment: HorizontalAlignment.Center
                                        verticalAlignment: VerticalAlignment.Center
                                    }
                                }
                                Label {
                                    topMargin: ui.du(0.5)
                                    bottomMargin: 0
                                    horizontalAlignment: HorizontalAlignment.Center
                                    text: backend.i18n.audioCall
                                    textStyle {
                                        fontSize: FontSize.XXSmall
                                        color: Color.create(threadInfoSheet.fgSecondary)
                                    }
                                }
                            }

                            // 2. Profile
                            Container {
                                visible: backend.activeThreadCanCall
                                layoutProperties: StackLayoutProperties {
                                    spaceQuota: 1
                                }
                                gestureHandlers: [
                                    TapHandler {
                                        onTapped: {
                                            backend.openActiveThreadProfile();
                                        }
                                    }
                                ]
                                Container {
                                    horizontalAlignment: HorizontalAlignment.Center
                                    preferredWidth: ui.du(7.8 * threadInfoSheet.z)
                                    preferredHeight: ui.du(7.8 * threadInfoSheet.z)
                                    layout: DockLayout {
                                    }
                                    ImageView {
                                        imageSource: "asset:///icons/circle.png"
                                        filterColor: Color.create(threadInfoSheet.surfaceCircle)
                                        loadEffect: ImageViewLoadEffect.None
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        verticalAlignment: VerticalAlignment.Fill
                                    }
                                    ImageView {
                                        imageSource: "asset:///icons/ic_account.png"
                                        filterColor: Color.create(threadInfoSheet.fgPrimary)
                                        loadEffect: ImageViewLoadEffect.None
                                        preferredWidth: ui.du(3.8 * threadInfoSheet.z)
                                        preferredHeight: ui.du(3.8 * threadInfoSheet.z)
                                        horizontalAlignment: HorizontalAlignment.Center
                                        verticalAlignment: VerticalAlignment.Center
                                    }
                                }
                                Label {
                                    topMargin: ui.du(0.5)
                                    bottomMargin: 0
                                    horizontalAlignment: HorizontalAlignment.Center
                                    text: backend.i18n.profile
                                    textStyle {
                                        fontSize: FontSize.XXSmall
                                        color: Color.create(threadInfoSheet.fgSecondary)
                                    }
                                }
                            }

                            // 3. Mute / Unmute
                            Container {
                                layoutProperties: StackLayoutProperties {
                                    spaceQuota: 1
                                }
                                gestureHandlers: [
                                    TapHandler {
                                        onTapped: {
                                            muteSheet.open();
                                        }
                                    }
                                ]
                                Container {
                                    horizontalAlignment: HorizontalAlignment.Center
                                    preferredWidth: ui.du(7.8 * threadInfoSheet.z)
                                    preferredHeight: ui.du(7.8 * threadInfoSheet.z)
                                    layout: DockLayout {
                                    }
                                    ImageView {
                                        imageSource: "asset:///icons/circle.png"
                                        filterColor: backend.activeThreadMuted ? Color.create("#0092CC") : Color.create(threadInfoSheet.surfaceCircle)
                                        loadEffect: ImageViewLoadEffect.None
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        verticalAlignment: VerticalAlignment.Fill
                                    }
                                    ImageView {
                                        imageSource: backend.activeThreadMuted ? "asset:///icons/ic_mute.png" : "asset:///icons/ic_unmute.png"
                                        filterColor: backend.activeThreadMuted ? Color.White : Color.create(threadInfoSheet.fgPrimary)
                                        loadEffect: ImageViewLoadEffect.None
                                        preferredWidth: ui.du(3.8 * threadInfoSheet.z)
                                        preferredHeight: ui.du(3.8 * threadInfoSheet.z)
                                        horizontalAlignment: HorizontalAlignment.Center
                                        verticalAlignment: VerticalAlignment.Center
                                    }
                                }
                                Label {
                                    topMargin: ui.du(0.5)
                                    bottomMargin: 0
                                    horizontalAlignment: HorizontalAlignment.Center
                                    text: backend.activeThreadMuted ? backend.i18n.unmute : backend.i18n.mute
                                    textStyle {
                                        fontSize: FontSize.XXSmall
                                        color: Color.create(threadInfoSheet.fgSecondary)
                                    }
                                }
                            }

                            // 4. Search in Conversation
                            Container {
                                layoutProperties: StackLayoutProperties {
                                    spaceQuota: 1
                                }
                                gestureHandlers: [
                                    TapHandler {
                                        onTapped: {
                                            threadInfoSheet.showMedia = false;
                                            threadInfoSheet.showSearch = !threadInfoSheet.showSearch;
                                            if (threadInfoSheet.showSearch) {
                                                chatSearchField.requestFocus();
                                            }
                                        }
                                    }
                                ]
                                Container {
                                    horizontalAlignment: HorizontalAlignment.Center
                                    preferredWidth: ui.du(7.8 * threadInfoSheet.z)
                                    preferredHeight: ui.du(7.8 * threadInfoSheet.z)
                                    layout: DockLayout {
                                    }
                                    ImageView {
                                        imageSource: "asset:///icons/circle.png"
                                        filterColor: threadInfoSheet.showSearch ? Color.create("#0092CC") : Color.create(threadInfoSheet.surfaceCircle)
                                        loadEffect: ImageViewLoadEffect.None
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        verticalAlignment: VerticalAlignment.Fill
                                    }
                                    ImageView {
                                        imageSource: "asset:///icons/ic_search.png"
                                        filterColor: threadInfoSheet.showSearch ? Color.White : Color.create(threadInfoSheet.fgPrimary)
                                        loadEffect: ImageViewLoadEffect.None
                                        preferredWidth: ui.du(3.8 * threadInfoSheet.z)
                                        preferredHeight: ui.du(3.8 * threadInfoSheet.z)
                                        horizontalAlignment: HorizontalAlignment.Center
                                        verticalAlignment: VerticalAlignment.Center
                                    }
                                }
                                Label {
                                    topMargin: ui.du(0.5)
                                    bottomMargin: 0
                                    horizontalAlignment: HorizontalAlignment.Center
                                    text: backend.i18n.search
                                    textStyle {
                                        fontSize: FontSize.XXSmall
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
                                                preferredHeight: ui.px(2)
                                                background: Color.create(backend.lightMode ? "#E6E6E6" : "#242424")
                                            }
                                        }
                                    }
                                ]
                            }
                        }

                        // Inline Media, Files & Links Browser Panel
                        Container {
                            visible: threadInfoSheet.showMedia
                            topPadding: ui.du(1.8 * threadInfoSheet.z)
                            horizontalAlignment: HorizontalAlignment.Fill

                            SegmentedControl {
                                horizontalAlignment: HorizontalAlignment.Fill
                                Option {
                                    text: backend.i18n.tabPhotos
                                    value: "photos"
                                    selected: true
                                }
                                Option {
                                    text: backend.i18n.tabFiles
                                    value: "files"
                                }
                                Option {
                                    text: backend.i18n.tabLinks
                                    value: "links"
                                }
                                onSelectedValueChanged: {
                                    if (threadInfoSheet.showMedia) {
                                        threadInfoSheet.loadShared(selectedValue);
                                    }
                                }
                            }

                            Label {
                                visible: threadInfoSheet.sharedCount == 0
                                topMargin: ui.du(1.2)
                                bottomMargin: 0
                                horizontalAlignment: HorizontalAlignment.Center
                                text: backend.i18n.noSharedItems
                                textStyle {
                                    base: SystemDefaults.TextStyles.SmallText
                                    color: Color.create(threadInfoSheet.fgSecondary)
                                }
                            }

                            ListView {
                                id: sharedList
                                visible: threadInfoSheet.sharedCount > 0
                                horizontalAlignment: HorizontalAlignment.Fill
                                topMargin: ui.du(0.8)
                                preferredHeight: ui.du(36 * threadInfoSheet.z)
                                dataModel: ArrayDataModel {
                                    id: sharedModel
                                }
                                function openShared(item) {
                                    if (!item) {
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
                                            id: sharedRow
                                            horizontalAlignment: HorizontalAlignment.Fill
                                            topPadding: ui.du(0.8)
                                            bottomPadding: ui.du(0.8)
                                            layout: StackLayout {
                                                orientation: LayoutOrientation.LeftToRight
                                            }
                                            gestureHandlers: [
                                                TapHandler {
                                                    onTapped: {
                                                        sharedRow.ListItem.view.openShared(ListItemData);
                                                    }
                                                }
                                            ]
                                            Container {
                                                visible: ListItemData.image_url && ListItemData.image_url.length > 0
                                                rightPadding: ui.du(1.2)
                                                preferredWidth: ui.du(8.5)
                                                preferredHeight: ui.du(8.5)
                                                ImageView {
                                                    imageSource: ListItemData.image_url
                                                    loadEffect: ImageViewLoadEffect.None
                                                    scalingMethod: ScalingMethod.AspectFill
                                                    horizontalAlignment: HorizontalAlignment.Fill
                                                    verticalAlignment: VerticalAlignment.Fill
                                                }
                                            }
                                            Container {
                                                layoutProperties: StackLayoutProperties {
                                                    spaceQuota: 1
                                                }
                                                verticalAlignment: VerticalAlignment.Center
                                                Label {
                                                    topMargin: 0
                                                    bottomMargin: 0
                                                    text: (ListItemData.image_url && ListItemData.image_url.length > 0) ? (backend.i18n.photoFromPrefix + ListItemData.sender_name) :
                                                          (ListItemData.file_name && ListItemData.file_name.length > 0) ? ListItemData.file_name :
                                                          (ListItemData.link_title && ListItemData.link_title.length > 0) ? ListItemData.link_title : ListItemData.link_url
                                                    textFormat: TextFormat.Plain
                                                    multiline: true
                                                    textStyle {
                                                        base: SystemDefaults.TextStyles.SubtitleText
                                                        fontWeight: FontWeight.Bold
                                                        color: Color.create(backend.primaryText)
                                                    }
                                                }
                                                Label {
                                                    topMargin: ui.du(0.2)
                                                    bottomMargin: 0
                                                    text: ListItemData.sender_name + "  \u00B7  " + ListItemData.timeLabel + (ListItemData.file_size_label ? ("  \u00B7  " + ListItemData.file_size_label) : "")
                                                    textStyle {
                                                        base: SystemDefaults.TextStyles.SmallText
                                                        color: Color.create(backend.secondaryText)
                                                    }
                                                }
                                            }
                                        }
                                    }
                                ]
                            }
                        }
                    }

                    // ── Section 1: Customization & Media ─────────────────
                    Header {
                        title: backend.i18n.moreActions
                    }

                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        leftPadding: ui.du(2.4 * threadInfoSheet.z)
                        rightPadding: ui.du(2.4 * threadInfoSheet.z)

                        // Chat Bubble Accent Color (circular swatches + active checkmark)
                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            topPadding: ui.du(1.4 * threadInfoSheet.z)
                            bottomPadding: ui.du(1.4 * threadInfoSheet.z)

                            Label {
                                topMargin: 0
                                bottomMargin: 0
                                text: backend.i18n.chatColor
                                textStyle {
                                    base: SystemDefaults.TextStyles.BodyText
                                    color: Color.create(threadInfoSheet.fgPrimary)
                                }
                            }

                            Container {
                                topPadding: ui.du(1.0 * threadInfoSheet.z)
                                horizontalAlignment: HorizontalAlignment.Fill
                                layout: StackLayout {
                                    orientation: LayoutOrientation.LeftToRight
                                }

                                // Swatch 1: #0084FF
                                Container {
                                    preferredWidth: ui.du(5.4 * threadInfoSheet.z)
                                    preferredHeight: ui.du(5.4 * threadInfoSheet.z)
                                    rightMargin: ui.du(1.4 * threadInfoSheet.z)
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

                                // Swatch 2: #7C3AED
                                Container {
                                    preferredWidth: ui.du(5.4 * threadInfoSheet.z)
                                    preferredHeight: ui.du(5.4 * threadInfoSheet.z)
                                    rightMargin: ui.du(1.4 * threadInfoSheet.z)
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

                                // Swatch 3: #E11D48
                                Container {
                                    preferredWidth: ui.du(5.4 * threadInfoSheet.z)
                                    preferredHeight: ui.du(5.4 * threadInfoSheet.z)
                                    rightMargin: ui.du(1.4 * threadInfoSheet.z)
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

                                // Swatch 4: #10B981
                                Container {
                                    preferredWidth: ui.du(5.4 * threadInfoSheet.z)
                                    preferredHeight: ui.du(5.4 * threadInfoSheet.z)
                                    rightMargin: ui.du(1.4 * threadInfoSheet.z)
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

                                // Swatch 5: #F59E0B
                                Container {
                                    preferredWidth: ui.du(5.4 * threadInfoSheet.z)
                                    preferredHeight: ui.du(5.4 * threadInfoSheet.z)
                                    rightMargin: ui.du(1.4 * threadInfoSheet.z)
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

                                // Swatch 6: #475569
                                Container {
                                    preferredWidth: ui.du(5.4 * threadInfoSheet.z)
                                    preferredHeight: ui.du(5.4 * threadInfoSheet.z)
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
                            preferredHeight: ui.px(2)
                            background: Color.create(threadInfoSheet.hairlineColor)
                        }

                        // Media, files & links
                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            topPadding: ui.du(1.35 * threadInfoSheet.z)
                            bottomPadding: ui.du(1.35 * threadInfoSheet.z)
                            layout: StackLayout {
                                orientation: LayoutOrientation.LeftToRight
                            }
                            gestureHandlers: [
                                TapHandler {
                                    onTapped: {
                                        threadInfoSheet.showSearch = false;
                                        threadInfoSheet.showMedia = !threadInfoSheet.showMedia;
                                        if (threadInfoSheet.showMedia) {
                                            threadInfoSheet.loadShared(threadInfoSheet.mediaTab);
                                        }
                                    }
                                }
                            ]
                            ImageView {
                                imageSource: "asset:///icons/ic_image.png"
                                filterColor: Color.create(threadInfoSheet.iconTone)
                                loadEffect: ImageViewLoadEffect.None
                                preferredWidth: ui.du(4.0 * threadInfoSheet.z)
                                preferredHeight: ui.du(4.0 * threadInfoSheet.z)
                                verticalAlignment: VerticalAlignment.Center
                            }
                            Container {
                                leftPadding: ui.du(1.5 * threadInfoSheet.z)
                                verticalAlignment: VerticalAlignment.Center
                                layoutProperties: StackLayoutProperties {
                                    spaceQuota: 1
                                }
                                Label {
                                    topMargin: 0
                                    bottomMargin: 0
                                    text: backend.i18n.mediaFilesLinks
                                    textStyle {
                                        base: SystemDefaults.TextStyles.BodyText
                                        color: Color.create(threadInfoSheet.fgPrimary)
                                    }
                                }
                                Label {
                                    topMargin: ui.du(0.2)
                                    bottomMargin: 0
                                    text: backend.activeThreadMediaSummary
                                    textStyle {
                                        base: SystemDefaults.TextStyles.SubtitleText
                                        color: Color.create(threadInfoSheet.fgSecondary)
                                    }
                                }
                            }
                            Label {
                                text: threadInfoSheet.showMedia ? "\u25B2" : "\u25BC"
                                topMargin: 0
                                bottomMargin: 0
                                verticalAlignment: VerticalAlignment.Center
                                textStyle {
                                    base: SystemDefaults.TextStyles.SmallText
                                    color: Color.create(threadInfoSheet.fgTertiary)
                                }
                            }
                        }

                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            preferredHeight: ui.px(2)
                            background: Color.create(threadInfoSheet.hairlineColor)
                        }

                        // Load older messages
                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            topPadding: ui.du(1.35 * threadInfoSheet.z)
                            bottomPadding: ui.du(1.5 * threadInfoSheet.z)
                            opacity: (!backend.busy && backend.hasMoreHistory) ? 1.0 : 0.45
                            layout: StackLayout {
                                orientation: LayoutOrientation.LeftToRight
                            }
                            gestureHandlers: [
                                TapHandler {
                                    onTapped: {
                                        if (!backend.busy && backend.hasMoreHistory) {
                                            threadInfoSheet.close();
                                            backend.loadOlderMessages();
                                        }
                                    }
                                }
                            ]
                            ImageView {
                                imageSource: "asset:///icons/ic_history.png"
                                filterColor: Color.create(threadInfoSheet.iconTone)
                                loadEffect: ImageViewLoadEffect.None
                                preferredWidth: ui.du(4.0 * threadInfoSheet.z)
                                preferredHeight: ui.du(4.0 * threadInfoSheet.z)
                                verticalAlignment: VerticalAlignment.Center
                            }
                            Label {
                                leftMargin: ui.du(1.5 * threadInfoSheet.z)
                                topMargin: 0
                                bottomMargin: 0
                                verticalAlignment: VerticalAlignment.Center
                                text: backend.hasMoreHistory ? backend.i18n.loadOlder : backend.i18n.allHistoryLoaded
                                layoutProperties: StackLayoutProperties {
                                    spaceQuota: 1
                                }
                                textStyle {
                                    base: SystemDefaults.TextStyles.BodyText
                                    color: Color.create(threadInfoSheet.fgPrimary)
                                }
                            }
                        }
                    }

                    // ── Section 2: Group Management (group chats only) ───
                    Container {
                        visible: backend.activeThreadIsGroup
                        horizontalAlignment: HorizontalAlignment.Fill

                        Header {
                            title: backend.i18n.groupManagement
                            subtitle: backend.activeThreadParticipants.length > 0 ? ("" + backend.activeThreadParticipants.length) : ""
                        }

                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            leftPadding: ui.du(2.4 * threadInfoSheet.z)
                            rightPadding: ui.du(2.4 * threadInfoSheet.z)

                            // Rename group
                            Container {
                                horizontalAlignment: HorizontalAlignment.Fill
                                topPadding: ui.du(1.35 * threadInfoSheet.z)
                                bottomPadding: ui.du(1.35 * threadInfoSheet.z)
                                layout: StackLayout { orientation: LayoutOrientation.LeftToRight }
                                gestureHandlers: [
                                    TapHandler {
                                        onTapped: {
                                            renameField.text = backend.activeThreadName;
                                            renameSheet.open();
                                        }
                                    }
                                ]
                                ImageView {
                                    imageSource: "asset:///icons/ic_info.png"
                                    filterColor: Color.create(threadInfoSheet.iconTone)
                                    loadEffect: ImageViewLoadEffect.None
                                    preferredWidth: ui.du(4.0 * threadInfoSheet.z)
                                    preferredHeight: ui.du(4.0 * threadInfoSheet.z)
                                    verticalAlignment: VerticalAlignment.Center
                                }
                                Label {
                                    leftMargin: ui.du(1.5 * threadInfoSheet.z)
                                    topMargin: 0
                                    bottomMargin: 0
                                    verticalAlignment: VerticalAlignment.Center
                                    text: backend.i18n.renameGroup
                                    layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                                    textStyle { base: SystemDefaults.TextStyles.BodyText; color: Color.create(threadInfoSheet.fgPrimary) }
                                }
                            }

                            Container { horizontalAlignment: HorizontalAlignment.Fill; preferredHeight: ui.px(2); background: Color.create(threadInfoSheet.hairlineColor) }

                            // Change group photo
                            Container {
                                horizontalAlignment: HorizontalAlignment.Fill
                                topPadding: ui.du(1.35 * threadInfoSheet.z)
                                bottomPadding: ui.du(1.35 * threadInfoSheet.z)
                                layout: StackLayout { orientation: LayoutOrientation.LeftToRight }
                                gestureHandlers: [
                                    TapHandler {
                                        onTapped: {
                                            groupPhotoPicker.open();
                                        }
                                    }
                                ]
                                ImageView {
                                    imageSource: "asset:///icons/ic_camera.png"
                                    filterColor: Color.create(threadInfoSheet.iconTone)
                                    loadEffect: ImageViewLoadEffect.None
                                    preferredWidth: ui.du(4.0 * threadInfoSheet.z)
                                    preferredHeight: ui.du(4.0 * threadInfoSheet.z)
                                    verticalAlignment: VerticalAlignment.Center
                                }
                                Label {
                                    leftMargin: ui.du(1.5 * threadInfoSheet.z)
                                    topMargin: 0
                                    bottomMargin: 0
                                    verticalAlignment: VerticalAlignment.Center
                                    text: backend.i18n.changeGroupPhoto
                                    layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                                    textStyle { base: SystemDefaults.TextStyles.BodyText; color: Color.create(threadInfoSheet.fgPrimary) }
                                }
                            }

                            Container { horizontalAlignment: HorizontalAlignment.Fill; preferredHeight: ui.px(2); background: Color.create(threadInfoSheet.hairlineColor) }

                            // Add members
                            Container {
                                horizontalAlignment: HorizontalAlignment.Fill
                                topPadding: ui.du(1.35 * threadInfoSheet.z)
                                bottomPadding: ui.du(1.35 * threadInfoSheet.z)
                                layout: StackLayout { orientation: LayoutOrientation.LeftToRight }
                                gestureHandlers: [
                                    TapHandler {
                                        onTapped: {
                                            addMembersSearchField.text = "";
                                            backend.searchContacts("");
                                            addMembersSheet.open();
                                        }
                                    }
                                ]
                                ImageView {
                                    imageSource: "asset:///icons/ic_account.png"
                                    filterColor: Color.create(threadInfoSheet.iconTone)
                                    loadEffect: ImageViewLoadEffect.None
                                    preferredWidth: ui.du(4.0 * threadInfoSheet.z)
                                    preferredHeight: ui.du(4.0 * threadInfoSheet.z)
                                    verticalAlignment: VerticalAlignment.Center
                                }
                                Label {
                                    leftMargin: ui.du(1.5 * threadInfoSheet.z)
                                    topMargin: 0
                                    bottomMargin: 0
                                    verticalAlignment: VerticalAlignment.Center
                                    text: backend.i18n.addMembers
                                    layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                                    textStyle { base: SystemDefaults.TextStyles.BodyText; color: Color.create(threadInfoSheet.fgPrimary) }
                                }
                            }

                            // Group invite link
                            Container {
                                visible: backend.activeThreadInviteLink.length > 0
                                horizontalAlignment: HorizontalAlignment.Fill

                                Container { horizontalAlignment: HorizontalAlignment.Fill; preferredHeight: ui.px(2); background: Color.create(threadInfoSheet.hairlineColor) }

                                Container {
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    topPadding: ui.du(1.35 * threadInfoSheet.z)
                                    bottomPadding: ui.du(1.35 * threadInfoSheet.z)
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
                                        preferredWidth: ui.du(4.0 * threadInfoSheet.z)
                                        preferredHeight: ui.du(4.0 * threadInfoSheet.z)
                                        verticalAlignment: VerticalAlignment.Center
                                    }
                                    Container {
                                        leftPadding: ui.du(1.5 * threadInfoSheet.z)
                                        verticalAlignment: VerticalAlignment.Center
                                        layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                                        Label {
                                            topMargin: 0
                                            bottomMargin: 0
                                            text: backend.i18n.inviteLink
                                            textStyle { base: SystemDefaults.TextStyles.BodyText; color: Color.create(threadInfoSheet.fgPrimary) }
                                        }
                                        Label {
                                            topMargin: ui.du(0.2)
                                            bottomMargin: 0
                                            text: backend.activeThreadInviteLink
                                            multiline: false
                                            textStyle { base: SystemDefaults.TextStyles.SmallText; color: Color.create(threadInfoSheet.fgSecondary) }
                                        }
                                    }
                                }
                            }

                            Container {
                                visible: backend.activeThreadParticipants.length > 0
                                horizontalAlignment: HorizontalAlignment.Fill
                                preferredHeight: ui.px(2)
                                background: Color.create(threadInfoSheet.hairlineColor)
                            }

                            Label {
                                visible: backend.activeThreadParticipants.length > 0
                                topMargin: ui.du(1.2 * threadInfoSheet.z)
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
                                preferredHeight: Math.min(ui.du(30.0 * threadInfoSheet.z), ui.du(6.6 * threadInfoSheet.z) * Math.max(1, backend.activeThreadParticipants.length))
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

                    // ── Section 3: Privacy & Support ─────────────────────
                    Header {
                        title: backend.i18n.privacySupport
                    }

                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        leftPadding: ui.du(2.4 * threadInfoSheet.z)
                        rightPadding: ui.du(2.4 * threadInfoSheet.z)

                        // Notifications status
                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            topPadding: ui.du(1.35 * threadInfoSheet.z)
                            bottomPadding: ui.du(1.35 * threadInfoSheet.z)
                            layout: StackLayout { orientation: LayoutOrientation.LeftToRight }
                            gestureHandlers: [
                                TapHandler {
                                    onTapped: {
                                        muteSheet.open();
                                    }
                                }
                            ]
                            ImageView {
                                imageSource: backend.activeThreadMuted ? "asset:///icons/ic_mute.png" : "asset:///icons/ic_unmute.png"
                                filterColor: Color.create(threadInfoSheet.iconTone)
                                loadEffect: ImageViewLoadEffect.None
                                preferredWidth: ui.du(4.0 * threadInfoSheet.z)
                                preferredHeight: ui.du(4.0 * threadInfoSheet.z)
                                verticalAlignment: VerticalAlignment.Center
                            }
                            Label {
                                leftMargin: ui.du(1.5 * threadInfoSheet.z)
                                topMargin: 0
                                bottomMargin: 0
                                verticalAlignment: VerticalAlignment.Center
                                layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                                text: backend.i18n.notificationsLabel
                                textStyle { base: SystemDefaults.TextStyles.BodyText; color: Color.create(threadInfoSheet.fgPrimary) }
                            }
                            Label {
                                topMargin: 0
                                bottomMargin: 0
                                verticalAlignment: VerticalAlignment.Center
                                text: backend.activeThreadMuted ? backend.i18n.notificationsMuted : backend.i18n.notificationsOn
                                textStyle {
                                    base: SystemDefaults.TextStyles.SmallText
                                    color: Color.create(backend.activeThreadMuted ? "#EF4444" : threadInfoSheet.fgTertiary)
                                }
                            }
                        }

                        Container { horizontalAlignment: HorizontalAlignment.Fill; preferredHeight: ui.px(2); background: Color.create(threadInfoSheet.hairlineColor) }

                        // Pin / Unpin conversation
                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            topPadding: ui.du(1.35 * threadInfoSheet.z)
                            bottomPadding: ui.du(1.35 * threadInfoSheet.z)
                            layout: StackLayout { orientation: LayoutOrientation.LeftToRight }
                            gestureHandlers: [
                                TapHandler {
                                    onTapped: {
                                        backend.toggleActiveThreadPinned();
                                    }
                                }
                            ]
                            ImageView {
                                imageSource: "asset:///icons/ic_compact.png"
                                filterColor: Color.create(backend.activeThreadPinned ? threadInfoSheet.accentInfo : threadInfoSheet.iconTone)
                                loadEffect: ImageViewLoadEffect.None
                                preferredWidth: ui.du(4.0 * threadInfoSheet.z)
                                preferredHeight: ui.du(4.0 * threadInfoSheet.z)
                                verticalAlignment: VerticalAlignment.Center
                            }
                            Label {
                                leftMargin: ui.du(1.5 * threadInfoSheet.z)
                                topMargin: 0
                                bottomMargin: 0
                                verticalAlignment: VerticalAlignment.Center
                                layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                                text: backend.activeThreadPinned ? backend.i18n.unpin : backend.i18n.pin
                                textStyle { base: SystemDefaults.TextStyles.BodyText; color: Color.create(threadInfoSheet.fgPrimary) }
                            }
                        }

                        Container { horizontalAlignment: HorizontalAlignment.Fill; preferredHeight: ui.px(2); background: Color.create(threadInfoSheet.hairlineColor) }

                        // Archive / Unarchive conversation
                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            topPadding: ui.du(1.35 * threadInfoSheet.z)
                            bottomPadding: ui.du(1.35 * threadInfoSheet.z)
                            layout: StackLayout { orientation: LayoutOrientation.LeftToRight }
                            gestureHandlers: [
                                TapHandler {
                                    onTapped: {
                                        backend.toggleActiveThreadArchived();
                                    }
                                }
                            ]
                            ImageView {
                                imageSource: "asset:///icons/ic_minimize.png"
                                filterColor: Color.create(backend.activeThreadArchived ? threadInfoSheet.accentInfo : threadInfoSheet.iconTone)
                                loadEffect: ImageViewLoadEffect.None
                                preferredWidth: ui.du(4.0 * threadInfoSheet.z)
                                preferredHeight: ui.du(4.0 * threadInfoSheet.z)
                                verticalAlignment: VerticalAlignment.Center
                            }
                            Label {
                                leftMargin: ui.du(1.5 * threadInfoSheet.z)
                                topMargin: 0
                                bottomMargin: 0
                                verticalAlignment: VerticalAlignment.Center
                                layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                                text: backend.activeThreadArchived ? backend.i18n.unarchive : backend.i18n.archive
                                textStyle { base: SystemDefaults.TextStyles.BodyText; color: Color.create(threadInfoSheet.fgPrimary) }
                            }
                        }

                        // Disappearing messages status
                        Container {
                            visible: backend.activeThreadDisappearingText.length > 0
                            horizontalAlignment: HorizontalAlignment.Fill

                            Container { horizontalAlignment: HorizontalAlignment.Fill; preferredHeight: ui.px(2); background: Color.create(threadInfoSheet.hairlineColor) }

                            Container {
                                horizontalAlignment: HorizontalAlignment.Fill
                                topPadding: ui.du(1.35 * threadInfoSheet.z)
                                bottomPadding: ui.du(1.35 * threadInfoSheet.z)
                                layout: StackLayout { orientation: LayoutOrientation.LeftToRight }
                                ImageView {
                                    imageSource: "asset:///icons/ic_history.png"
                                    filterColor: Color.create(threadInfoSheet.iconTone)
                                    loadEffect: ImageViewLoadEffect.None
                                    preferredWidth: ui.du(4.0 * threadInfoSheet.z)
                                    preferredHeight: ui.du(4.0 * threadInfoSheet.z)
                                    verticalAlignment: VerticalAlignment.Center
                                }
                                Label {
                                    leftMargin: ui.du(1.5 * threadInfoSheet.z)
                                    topMargin: 0
                                    bottomMargin: 0
                                    verticalAlignment: VerticalAlignment.Center
                                    layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                                    text: backend.i18n.disappearingMessages
                                    textStyle { base: SystemDefaults.TextStyles.BodyText; color: Color.create(threadInfoSheet.fgPrimary) }
                                }
                                Label {
                                    topMargin: 0
                                    bottomMargin: 0
                                    verticalAlignment: VerticalAlignment.Center
                                    text: backend.activeThreadDisappearingText
                                    textStyle { base: SystemDefaults.TextStyles.SmallText; color: Color.create(threadInfoSheet.fgTertiary) }
                                }
                            }
                        }

                        Container { horizontalAlignment: HorizontalAlignment.Fill; preferredHeight: ui.px(2); background: Color.create(threadInfoSheet.hairlineColor) }

                        // End-to-end encryption status
                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            topPadding: ui.du(1.35 * threadInfoSheet.z)
                            bottomPadding: ui.du(1.35 * threadInfoSheet.z)
                            layout: StackLayout { orientation: LayoutOrientation.LeftToRight }
                            ImageView {
                                imageSource: "asset:///icons/ic_lock.png"
                                filterColor: Color.create(backend.activeThreadEncrypted ? threadInfoSheet.accentInfo : threadInfoSheet.iconTone)
                                loadEffect: ImageViewLoadEffect.None
                                preferredWidth: ui.du(4.0 * threadInfoSheet.z)
                                preferredHeight: ui.du(4.0 * threadInfoSheet.z)
                                verticalAlignment: VerticalAlignment.Center
                            }
                            Container {
                                leftPadding: ui.du(1.5 * threadInfoSheet.z)
                                verticalAlignment: VerticalAlignment.Center
                                layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                                Label {
                                    topMargin: 0
                                    bottomMargin: 0
                                    text: backend.i18n.e2eeLabel
                                    textStyle { base: SystemDefaults.TextStyles.BodyText; color: Color.create(threadInfoSheet.fgPrimary) }
                                }
                                Label {
                                    topMargin: ui.du(0.2)
                                    bottomMargin: 0
                                    text: backend.activeThreadEncrypted ? (backend.e2eeConnected ? backend.i18n.active : (backend.e2eeStatus.length > 0 ? backend.e2eeStatus : backend.i18n.connectingCall)) : backend.i18n.standardChat
                                    textStyle { base: SystemDefaults.TextStyles.SubtitleText; color: Color.create(threadInfoSheet.fgSecondary) }
                                }
                            }
                        }

                        // Encrypted history PIN & Reconnect E2EE
                        Container {
                            visible: backend.activeThreadEncrypted
                            horizontalAlignment: HorizontalAlignment.Fill

                            Container { horizontalAlignment: HorizontalAlignment.Fill; preferredHeight: ui.px(2); background: Color.create(threadInfoSheet.hairlineColor) }

                            Container {
                                horizontalAlignment: HorizontalAlignment.Fill
                                topPadding: ui.du(1.35 * threadInfoSheet.z)
                                bottomPadding: ui.du(1.35 * threadInfoSheet.z)
                                layout: StackLayout { orientation: LayoutOrientation.LeftToRight }
                                gestureHandlers: [
                                    TapHandler {
                                        onTapped: {
                                            if (backend.e2eeConnected && !backend.historyEnrolled) {
                                                threadInfoSheet.close();
                                                threadInfoSheet.unlockPinRequested();
                                            }
                                        }
                                    }
                                ]
                                ImageView {
                                    imageSource: "asset:///icons/ic_key.png"
                                    filterColor: Color.create(threadInfoSheet.iconTone)
                                    loadEffect: ImageViewLoadEffect.None
                                    preferredWidth: ui.du(4.0 * threadInfoSheet.z)
                                    preferredHeight: ui.du(4.0 * threadInfoSheet.z)
                                    verticalAlignment: VerticalAlignment.Center
                                }
                                Container {
                                    leftPadding: ui.du(1.5 * threadInfoSheet.z)
                                    verticalAlignment: VerticalAlignment.Center
                                    layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                                    Label {
                                        topMargin: 0
                                        bottomMargin: 0
                                        text: backend.i18n.encryptedHistory
                                        textStyle { base: SystemDefaults.TextStyles.BodyText; color: Color.create(threadInfoSheet.fgPrimary) }
                                    }
                                    Label {
                                        topMargin: ui.du(0.2)
                                        bottomMargin: 0
                                        text: backend.historyEnrolled ? backend.i18n.unlockedLabel : backend.i18n.tapToUnlockPin
                                        textStyle { base: SystemDefaults.TextStyles.SubtitleText; color: Color.create(threadInfoSheet.fgSecondary) }
                                    }
                                }
                            }

                            Container { horizontalAlignment: HorizontalAlignment.Fill; preferredHeight: ui.px(2); background: Color.create(threadInfoSheet.hairlineColor) }

                            Container {
                                horizontalAlignment: HorizontalAlignment.Fill
                                topPadding: ui.du(1.35 * threadInfoSheet.z)
                                bottomPadding: ui.du(1.35 * threadInfoSheet.z)
                                layout: StackLayout { orientation: LayoutOrientation.LeftToRight }
                                gestureHandlers: [
                                    TapHandler {
                                        onTapped: {
                                            backend.reconnectE2EE();
                                            threadInfoSheet.close();
                                        }
                                    }
                                ]
                                ImageView {
                                    imageSource: "asset:///icons/ic_refresh.png"
                                    filterColor: Color.create(threadInfoSheet.iconTone)
                                    loadEffect: ImageViewLoadEffect.None
                                    preferredWidth: ui.du(4.0 * threadInfoSheet.z)
                                    preferredHeight: ui.du(4.0 * threadInfoSheet.z)
                                    verticalAlignment: VerticalAlignment.Center
                                }
                                Label {
                                    leftMargin: ui.du(1.5 * threadInfoSheet.z)
                                    topMargin: 0
                                    bottomMargin: 0
                                    verticalAlignment: VerticalAlignment.Center
                                    text: backend.i18n.reconnectE2eeSession
                                    layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                                    textStyle { base: SystemDefaults.TextStyles.BodyText; color: Color.create(threadInfoSheet.fgPrimary) }
                                }
                            }
                        }

                        // Leave Group (destructive, bottom)
                        Container {
                            visible: backend.activeThreadIsGroup
                            horizontalAlignment: HorizontalAlignment.Fill

                            Container { horizontalAlignment: HorizontalAlignment.Fill; preferredHeight: ui.px(2); background: Color.create(threadInfoSheet.hairlineColor) }

                            Container {
                                horizontalAlignment: HorizontalAlignment.Fill
                                topPadding: ui.du(1.35 * threadInfoSheet.z)
                                bottomPadding: ui.du(1.35 * threadInfoSheet.z)
                                layout: StackLayout { orientation: LayoutOrientation.LeftToRight }
                                gestureHandlers: [
                                    TapHandler {
                                        onTapped: {
                                            leaveGroupDialog.show();
                                        }
                                    }
                                ]
                                ImageView {
                                    imageSource: "asset:///icons/ic_logout.png"
                                    filterColor: Color.create("#EF4444")
                                    loadEffect: ImageViewLoadEffect.None
                                    preferredWidth: ui.du(4.0 * threadInfoSheet.z)
                                    preferredHeight: ui.du(4.0 * threadInfoSheet.z)
                                    verticalAlignment: VerticalAlignment.Center
                                }
                                Label {
                                    leftMargin: ui.du(1.5 * threadInfoSheet.z)
                                    topMargin: 0
                                    bottomMargin: 0
                                    verticalAlignment: VerticalAlignment.Center
                                    text: backend.i18n.leaveGroup
                                    layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                                    textStyle { base: SystemDefaults.TextStyles.BodyText; color: Color.create("#EF4444") }
                                }
                            }
                        }

                        // Block User (destructive, bottom)
                        Container {
                            visible: backend.activeThreadCanCall
                            horizontalAlignment: HorizontalAlignment.Fill

                            Container { horizontalAlignment: HorizontalAlignment.Fill; preferredHeight: ui.px(2); background: Color.create(threadInfoSheet.hairlineColor) }

                            Container {
                                horizontalAlignment: HorizontalAlignment.Fill
                                topPadding: ui.du(1.35 * threadInfoSheet.z)
                                bottomPadding: ui.du(1.35 * threadInfoSheet.z)
                                layout: StackLayout { orientation: LayoutOrientation.LeftToRight }
                                gestureHandlers: [
                                    TapHandler {
                                        onTapped: {
                                            blockUserDialog.show();
                                        }
                                    }
                                ]
                                ImageView {
                                    imageSource: "asset:///icons/ic_lock.png"
                                    filterColor: Color.create("#EF4444")
                                    loadEffect: ImageViewLoadEffect.None
                                    preferredWidth: ui.du(4.0 * threadInfoSheet.z)
                                    preferredHeight: ui.du(4.0 * threadInfoSheet.z)
                                    verticalAlignment: VerticalAlignment.Center
                                }
                                Label {
                                    leftMargin: ui.du(1.5 * threadInfoSheet.z)
                                    topMargin: 0
                                    bottomMargin: 0
                                    verticalAlignment: VerticalAlignment.Center
                                    text: backend.i18n.blockUser
                                    layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                                    textStyle { base: SystemDefaults.TextStyles.BodyText; color: Color.create("#EF4444") }
                                }
                            }
                        }

                        Container { horizontalAlignment: HorizontalAlignment.Fill; preferredHeight: ui.px(2); background: Color.create(threadInfoSheet.hairlineColor) }

                        // Delete Conversation (destructive, last item)
                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            topPadding: ui.du(1.35 * threadInfoSheet.z)
                            bottomPadding: ui.du(1.35 * threadInfoSheet.z)
                            layout: StackLayout { orientation: LayoutOrientation.LeftToRight }
                            gestureHandlers: [
                                TapHandler {
                                    onTapped: {
                                        deleteThreadDialog.show();
                                    }
                                }
                            ]
                            ImageView {
                                imageSource: "asset:///icons/ic_unsend.png"
                                filterColor: Color.create("#EF4444")
                                loadEffect: ImageViewLoadEffect.None
                                preferredWidth: ui.du(4.0 * threadInfoSheet.z)
                                preferredHeight: ui.du(4.0 * threadInfoSheet.z)
                                verticalAlignment: VerticalAlignment.Center
                            }
                            Label {
                                leftMargin: ui.du(1.5 * threadInfoSheet.z)
                                topMargin: 0
                                bottomMargin: 0
                                verticalAlignment: VerticalAlignment.Center
                                text: backend.i18n.deleteChat
                                layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                                textStyle { base: SystemDefaults.TextStyles.BodyText; color: Color.create("#EF4444") }
                            }
                        }
                    }
                }
            }
        }
    }

    attachedObjects: [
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
        }
    ]
}
