import bb.cascades 1.4
import bb.system 1.2

TabbedPane {
    id: mainTabs
    showTabsOnActionBar: false
    property variant emojiStyle: backend.bbmStyle ? bbmEmojiFontDef.style : emojiFontDef.style

    function syncCallsTab() {
        callsTabModel.clear();
        var list = backend.callHistory;
        if (list && list.length > 0) {
            callsTabModel.append(list);
        }
    }

    onActiveTabChanged: {
        if (activeTab !== peopleStoriesTab) {
            backend.freezeStories();
        }
        if (activeTab === chatsTab) {
            if (backend.showArchived) {
                backend.setShowArchived(false);
            }
        } else if (activeTab === archivedTab) {
            if (backend.showRequests) {
                backend.setShowRequests(false);
            }
            if (!backend.showArchived) {
                backend.setShowArchived(true);
            }
        } else if (activeTab === callsTab) {
            mainTabs.syncCallsTab();
            if (backend.loggedIn) {
                backend.fetchCallHistory();
            }
        } else if (activeTab === peopleStoriesTab) {
            rootPage.syncOnlineModel();
            if (backend.loggedIn && backend.contactsCount === 0) {
                backend.searchContacts("");
            }
            if (peopleMainSeg.selectedValue === 1 && backend.loggedIn) {
                if (backend.storiesCount === 0 && !backend.storiesLoading) {
                    backend.loadStories(false);
                } else if (backend.storiesCount > 0) {
                    backend.resumeStoryPreviews();
                }
            }
        }
    }

    Menu.definition: MenuDefinition {
        helpAction: HelpActionItem {
            title: backend.i18n.about
            imageSource: "asset:///icons/ic_info.png"
            onTriggered: {
                rootPage.openInfo();
            }
        }
        settingsAction: SettingsActionItem {
            title: backend.i18n.settings
            imageSource: "asset:///icons/ic_settings.png"
            onTriggered: {
                rootPage.openSettings();
            }
        }
        actions: [
            ActionItem {
                title: backend.i18n.lockApp
                imageSource: "asset:///icons/ic_lock.png"
                enabled: backend.appLockEnabled && !backend.appLocked
                onTriggered: {
                    backend.lockAppNow();
                }
            }
        ]
    }

    onCreationCompleted: {
        backend.toast.connect(rootPage.showToast);
        backend.callChanged.connect(rootPage.syncCallSheet);
        rootPage.syncCallSheet();
        backend.appLockChanged.connect(rootPage.syncAppLockSheet);
        backend.loginSucceeded.connect(rootPage.onLoginSucceeded);
        backend.openThreadRequested.connect(rootPage.openThreadFromNotification);
        backend.threadsSummaryChanged.connect(rootPage.syncOnlineModel);
        backend.callHistoryChanged.connect(mainTabs.syncCallsTab);
        rootPage.syncOnlineModel();
        rootPage.syncAppLockSheet();
        mainTabs.syncCallsTab();
        if (backend.loggedIn) {
            backend.fetchCallHistory();
        }
        Application.setCover(coverDef.createObject());
    }

    Tab {
        id: chatsTab
        title: backend.i18n.chats
        imageSource: "asset:///icons/ic_send.png"

        NavigationPane {
            id: nav
            property variant emojiStyle: mainTabs.emojiStyle

    onPopTransitionEnded: {
        if (page == rootPage) {
            return;
        }
        if (page.boundThreadId && page.boundThreadId == backend.activeThreadId) {
            backend.closeThread();
        }
        if (page.boundCommunityId && page.boundCommunityId == backend.activeCommunityId) {
            backend.closeCommunity();
        }
        if (page == rootPage.cachedChatPage) {
            if (page.resetForReuse) {
                page.resetForReuse();
            }
            rootPage.chatPageInUse = false;
            return;
        }
        if (page.cleanup) {
            page.cleanup();
        }
        page.destroy();
    }

    Page {
        id: rootPage
        actionBarVisibility: backend.loggedIn ? ChromeVisibility.Visible : ChromeVisibility.Hidden
        property bool searchOpen: false
        property bool callSheetOpen: false
        property bool pendingPinAfterLogin: false
        property bool bulkSelectMode: false
        property int bulkSelectedCount: 0
        property bool bulkHasUnread: false
        property string pendingDeleteThreadId: ""
        property variant cachedChatPage: null
        property bool chatPageInUse: false

        function acquireChatPage(tid) {
            var page;
            if (rootPage.cachedChatPage && !rootPage.chatPageInUse) {
                page = rootPage.cachedChatPage;
                rootPage.chatPageInUse = true;
            } else {
                page = chatPageDef.createObject();
                page.emojiStyle = nav.emojiStyle;
                page.backRequested.connect(rootPage.popChat);
                if (!rootPage.cachedChatPage) {
                    page.reusable = true;
                    rootPage.cachedChatPage = page;
                    rootPage.chatPageInUse = true;
                }
            }
            page.boundThreadId = tid;
            return page;
        }

        function showToast(msg) {
            toast.body = msg;
            toast.show();
        }

        function syncOnlineModel() {
            onlineModel.clear();
            var list = backend.onlineThreads;
            if (list && list.length > 0) {
                onlineModel.append(list);
            }
        }

        function syncAppLockSheet() {
            if (backend.appLocked) {
                if (!appLockSheet.opened) {
                    appLockOtp.clear();
                    appLockErrLabel.text = "";
                    appLockSheet.open();
                    appLockOtp.focusInput();
                }
            } else if (appLockSheet.opened) {
                appLockSheet.close();
            }
        }

        function syncCallSheet() {
            if (backend.callActive && !backend.callMinimized && !rootPage.callSheetOpen && !backend.appLocked) {
                callSheetOpen = true;
                var sheet = callSheetDef.createObject();
                sheet.closed.connect(rootPage.onCallSheetClosed);
                sheet.open();
            }
        }

        function onCallSheetClosed() {
            callSheetOpen = false;
        }

        function openSettings() {
            var sheet = settingsSheetDef.createObject();
            sheet.mainNavigation = nav;
            sheet.openLoginRequested.connect(rootPage.openNativeLoginShortcut);
            sheet.openPinRequested.connect(rootPage.openPin);
            sheet.openLogsRequested.connect(rootPage.openLogs);
            sheet.logoutRequested.connect(logoutDialog.show);
            sheet.open();
        }

        function openNativeLoginShortcut() {
            rootPage.openLogin("native");
        }

        function onLoginSucceeded() {
            if (!backend.historyEnrolled) {
                rootPage.pendingPinAfterLogin = true;
            }
            backend.fetchCallHistory();
        }

        function onLoginSheetClosed() {
            if (!rootPage.pendingPinAfterLogin) {
                return;
            }
            rootPage.pendingPinAfterLogin = false;
            if (backend.loggedIn && !backend.historyEnrolled) {
                rootPage.openPin();
            }
        }

        function openLogin(mode) {
            var sheet = loginSheetDef.createObject();
            sheet.initMode(mode && mode.length > 0 ? mode : "native");
            sheet.closed.connect(rootPage.onLoginSheetClosed);
            sheet.open();
        }

        function openLogs() {
            var sheet = logSheetDef.createObject();
            sheet.open();
        }

        function openInfo() {
            var sheet = aboutSheetDef.createObject();
            sheet.open();
        }

        function onNewChatSelected(id, name) {
            rootPage.openThreadFromNotification(id, name, false);
        }

        function openNewChat() {
            backend.searchContacts("");
            var sheet = newChatSheetDef.createObject();
            sheet.threadSelected.connect(rootPage.onNewChatSelected);
            sheet.open();
        }

        function openPin() {
            if (backend.historyEnrolled) {
                showToast(backend.i18n.e2eeAlreadyUnlocked);
                return;
            }
            var sheet = pinSheetDef.createObject();
            sheet.open();
        }

        function openStoryViewer(buckets, startIndex) {
            var sheet = storyViewerDef.createObject();
            sheet.openBucketList(buckets, startIndex);
            sheet.open();
        }

        function toggleSearch() {
            searchOpen = !searchOpen;
            if (searchOpen) {
                searchField.requestFocus();
            } else {
                searchField.text = "";
                backend.setThreadFilter("");
                searchField.loseFocus();
            }
        }

        function popChat() {
            if (nav.count() > 1 && nav.top != rootPage) {
                nav.pop();
            }
        }

        function syncBulkSelectionState() {
            var sel = threadList.selectionList();
            rootPage.bulkSelectedCount = sel.length;
            var hasUnread = false;
            for (var i = 0; i < sel.length; ++i) {
                var item = threadList.dataModel.data(sel[i]);
                if (item && !item.is_community_folder && item.unread_count > 0) {
                    hasUnread = true;
                    break;
                }
            }
            rootPage.bulkHasUnread = hasUnread;
        }

        function enterBulkSelect(indexPath) {
            rootPage.bulkSelectMode = true;
            threadList.clearSelection();
            if (indexPath && indexPath.length > 0) {
                threadList.select(indexPath, true);
            }
            rootPage.syncBulkSelectionState();
        }

        function exitBulkSelect() {
            threadList.clearSelection();
            rootPage.bulkSelectedCount = 0;
            rootPage.bulkHasUnread = false;
            rootPage.bulkSelectMode = false;
        }

        function selectedThreadIds() {
            var sel = threadList.selectionList();
            var ids = [];
            for (var i = 0; i < sel.length; ++i) {
                var item = threadList.dataModel.data(sel[i]);
                if (item && item.id && !item.is_community_folder) {
                    ids.push("" + item.id);
                }
            }
            return ids;
        }

        function toggleSelectAllThreads() {
            var total = threadList.dataModel ? threadList.dataModel.size() : 0;
            if (total > 0 && rootPage.bulkSelectedCount >= total) {
                threadList.clearSelection();
            } else {
                threadList.selectAll();
            }
            rootPage.syncBulkSelectionState();
        }

        function openImageViewer(url) {
            var sheet = imageViewerDef.createObject();
            sheet.setImage(url);
            sheet.open();
        }

        function openMetaAI() {
            mainTabs.activeTab = chatsTab;
            if (rootPage.searchOpen) {
                rootPage.toggleSearch();
            }
            if (nav.count() > 1 && nav.top != rootPage) {
                if (backend.activeThreadId == "156025504001094") {
                    return;
                }
                nav.pop();
            }
            backend.openThread("156025504001094", backend.i18n.metaAI, false);
            var page = metaAiPageDef.createObject();
            page.emojiStyle = nav.emojiStyle;
            page.boundThreadId = "156025504001094";
            page.backRequested.connect(rootPage.popChat);
            page.openImageRequested.connect(rootPage.openImageViewer);
            nav.push(page);
        }

        function openSubThread(tid, tname, enc) {
            if (!tid || tid.length == 0) {
                return;
            }
            backend.openThread(tid, tname, enc);
            var page = rootPage.acquireChatPage(tid);
            nav.push(page);
            if (backend.pendingShareLabel.length > 0) {
                backend.sendPendingShareToActiveThread();
            }
        }

        function openThreadFromNotification(tid, tname, enc) {
            if (!tid || tid.length == 0) {
                return;
            }
            mainTabs.activeTab = chatsTab;
            if (tid == "156025504001094") {
                rootPage.openMetaAI();
                return;
            }
            if (nav.count() > 1 && nav.top != rootPage) {
                if (backend.activeThreadId == tid) {
                    return;
                }
                nav.pop();
            }
            backend.openThread(tid, tname, enc);
            var page = rootPage.acquireChatPage(tid);
            nav.push(page);
        }

        titleBar: TitleBar {
            scrollBehavior: TitleBarScrollBehavior.Sticky
            kind: TitleBarKind.FreeForm
            kindProperties: FreeFormTitleBarKindProperties {
                content: Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                    leftPadding: backend.bbmStyle ? ui.du(1.4) : ui.du(2.0)
                    rightPadding: ui.du(1.0)
                    layout: StackLayout {
                        orientation: LayoutOrientation.LeftToRight
                    }

                    Container {
                        visible: backend.loggedIn && backend.bbmStyle
                        preferredWidth: ui.du(7.8)
                        preferredHeight: ui.du(7.8)
                        rightMargin: ui.du(1.4)
                        verticalAlignment: VerticalAlignment.Center
                        leftPadding: ui.px(2)
                        rightPadding: ui.px(2)
                        topPadding: ui.px(2)
                        bottomPadding: ui.px(2)
                        background: Color.create("#4B5563")
                        clipContentToBounds: true
                        layout: DockLayout {
                        }
                        Container {
                            visible: backend.userAvatarUrl.length == 0
                            horizontalAlignment: HorizontalAlignment.Fill
                            verticalAlignment: VerticalAlignment.Fill
                            background: Color.create("#0084FF")
                            layout: DockLayout {
                            }
                            Label {
                                text: backend.userName.length > 0 ? backend.userName.substring(0, 1).toUpperCase() : "M"
                                horizontalAlignment: HorizontalAlignment.Center
                                verticalAlignment: VerticalAlignment.Center
                                topMargin: 0
                                bottomMargin: 0
                                textStyle {
                                    fontSize: FontSize.Large
                                    fontWeight: FontWeight.Bold
                                    color: Color.White
                                }
                            }
                        }
                        ImageView {
                            visible: backend.userAvatarUrl.length > 0
                            imageSource: backend.userAvatarUrl
                            loadEffect: ImageViewLoadEffect.None
                            scalingMethod: ScalingMethod.AspectFill
                            horizontalAlignment: HorizontalAlignment.Fill
                            verticalAlignment: VerticalAlignment.Fill
                        }
                    }

                    Label {
                        layoutProperties: StackLayoutProperties {
                            spaceQuota: 1
                        }
                        verticalAlignment: VerticalAlignment.Center
                        text: backend.loggedIn ? (backend.showArchived ? backend.i18n.archivedChats : (backend.userName.length > 0 ? backend.userName : backend.i18n.chats)) : "MessengerX"
                        textFormat: TextFormat.Plain
                        topMargin: 0
                        bottomMargin: 0
                        textStyle {
                            base: nav.emojiStyle
                            fontSize: FontSize.Large
                            fontWeight: FontWeight.Bold
                            textAlign: TextAlign.Left
                            color: Color.create(backend.bbmStyle ? "#FFFFFF" : backend.primaryText)
                        }
                    }

                    Container {
                        visible: backend.loggedIn
                        preferredWidth: ui.du(7.4)
                        preferredHeight: ui.du(7.4)
                        verticalAlignment: VerticalAlignment.Center
                        layout: DockLayout {
                        }
                        gestureHandlers: [
                            TapHandler {
                                onTapped: {
                                    backend.refreshThreads();
                                }
                            }
                        ]
                        ImageView {
                            imageSource: "asset:///icons/ic_refresh.png"
                            filterColor: Color.create(backend.bbmStyle ? "#FFFFFF" : backend.primaryText)
                            loadEffect: ImageViewLoadEffect.None
                            preferredWidth: ui.du(4.6)
                            preferredHeight: ui.du(4.6)
                            horizontalAlignment: HorizontalAlignment.Center
                            verticalAlignment: VerticalAlignment.Center
                        }
                    }
                }
            }
        }

        shortcuts: [
            Shortcut {
                key: "s"
                enabled: backend.loggedIn && !rootPage.searchOpen && backend.activeThreadId.length == 0 && nav.top == rootPage
                onTriggered: {
                    rootPage.toggleSearch();
                }
            },
            Shortcut {
                key: "r"
                enabled: backend.loggedIn && !rootPage.searchOpen && backend.activeThreadId.length == 0 && nav.top == rootPage
                onTriggered: {
                    backend.refreshThreads();
                }
            },
            Shortcut {
                key: "t"
                enabled: backend.loggedIn && !rootPage.searchOpen && backend.activeThreadId.length == 0 && nav.top == rootPage
                onTriggered: {
                    threadList.scrollToPosition(ScrollPosition.Beginning, ScrollAnimation.Smooth);
                }
            },
            Shortcut {
                key: "b"
                enabled: backend.loggedIn && !rootPage.searchOpen && backend.activeThreadId.length == 0 && nav.top == rootPage
                onTriggered: {
                    threadList.scrollToPosition(ScrollPosition.End, ScrollAnimation.Smooth);
                }
            },
            Shortcut {
                key: "c"
                enabled: backend.loggedIn && !rootPage.searchOpen && backend.activeThreadId.length == 0 && nav.top == rootPage
                onTriggered: {
                    rootPage.openNewChat();
                }
            }
        ]

        Container {
            horizontalAlignment: HorizontalAlignment.Fill
            verticalAlignment: VerticalAlignment.Fill
            background: Color.create(backend.pageBg)
            layout: StackLayout {
                orientation: LayoutOrientation.TopToBottom
            }

            FocusSink {
            }

            Container {
                visible: !backend.daemonReady || (backend.loggedIn && (!backend.connected || !backend.e2eeConnected || backend.lastError.length > 0))
                horizontalAlignment: HorizontalAlignment.Fill
                background: (backend.lastError.length > 0 && (!backend.loggedIn || (backend.connected && backend.e2eeConnected))) ? Color.create(backend.lightMode ? "#FEE2E2" : "#3D1515") : Color.create(backend.surfaceBg)
                leftPadding: ui.du(2)
                rightPadding: ui.du(2)
                topPadding: ui.du(1)
                bottomPadding: ui.du(1)
                layout: StackLayout {
                    orientation: LayoutOrientation.LeftToRight
                }

                ActivityIndicator {
                    running: !backend.daemonReady || (backend.loggedIn && !backend.connected) || (backend.loggedIn && backend.connected && !backend.e2eeConnected)
                    preferredWidth: ui.du(3.4)
                    preferredHeight: ui.du(3.4)
                    verticalAlignment: VerticalAlignment.Center
                }

                Label {
                    leftMargin: ui.du(1)
                    text: backend.statusText
                    multiline: true
                    verticalAlignment: VerticalAlignment.Center
                    layoutProperties: StackLayoutProperties {
                        spaceQuota: 1
                    }
                    textStyle {
                        fontSize: FontSize.XSmall
                        color: (backend.lastError.length > 0 && (!backend.loggedIn || (backend.connected && backend.e2eeConnected))) ? Color.create(backend.lightMode ? "#B91C1C" : "#FF9E9E") : Color.create(backend.secondaryText)
                    }
                }
            }

            CallBanner {
            }

            Container {
                visible: backend.updateBannerVisible && backend.loggedIn
                horizontalAlignment: HorizontalAlignment.Fill
                background: Color.create(backend.lightMode ? "#DCFCE7" : "#0A2E1A")
                leftPadding: ui.du(1.6)
                rightPadding: ui.du(1.4)
                topPadding: ui.du(0.9)
                bottomPadding: ui.du(0.9)
                layout: StackLayout {
                    orientation: LayoutOrientation.LeftToRight
                }

                Container {
                    layoutProperties: StackLayoutProperties {
                        spaceQuota: 1
                    }
                    verticalAlignment: VerticalAlignment.Center
                    layout: StackLayout {
                        orientation: LayoutOrientation.TopToBottom
                    }
                    Label {
                        text: backend.updateDownloadedPath.length > 0
                            ? backend.i18n.updateSaved
                            : (backend.i18n.updateAvailableTitle + " v" + backend.updateVersion)
                        textFormat: TextFormat.Plain
                        textStyle {
                            fontSize: FontSize.XSmall
                            fontWeight: FontWeight.Bold
                            color: Color.create(backend.primaryText)
                        }
                    }
                    Label {
                        visible: backend.updateDownloading || backend.updateDownloadedPath.length > 0
                        text: backend.updateDownloading
                            ? (backend.i18n.updateDownloading + " " + backend.updateProgress + "%")
                            : backend.updateDownloadedPath
                        textFormat: TextFormat.Plain
                        multiline: true
                        textStyle {
                            fontSize: FontSize.XXSmall
                            color: Color.create(backend.secondaryText)
                        }
                    }
                }

                Container {
                    visible: backend.updateDownloadedPath.length === 0
                    leftPadding: ui.du(0.8)
                    verticalAlignment: VerticalAlignment.Center
                    Button {
                        text: backend.updateDownloading ? (backend.updateProgress + "%") : backend.i18n.updateDownload
                        enabled: !backend.updateDownloading
                        focusPolicy: FocusPolicy.None
                        onClicked: {
                            backend.downloadUpdate();
                        }
                    }
                }

                Container {
                    leftPadding: ui.du(0.6)
                    verticalAlignment: VerticalAlignment.Center
                    Button {
                        text: "\u2715"
                        preferredWidth: ui.du(5.0)
                        focusPolicy: FocusPolicy.None
                        onClicked: {
                            backend.dismissUpdateBanner();
                        }
                    }
                }
            }

            Container {
                visible: backend.pendingShareLabel.length > 0 && backend.loggedIn
                horizontalAlignment: HorizontalAlignment.Fill
                background: Color.create(backend.lightMode ? "#E0F2FE" : "#0C2D48")
                leftPadding: ui.du(1.6)
                rightPadding: ui.du(1.4)
                topPadding: ui.du(0.9)
                bottomPadding: ui.du(0.9)
                layout: StackLayout {
                    orientation: LayoutOrientation.LeftToRight
                }

                Container {
                    layoutProperties: StackLayoutProperties {
                        spaceQuota: 1
                    }
                    verticalAlignment: VerticalAlignment.Center
                    layout: StackLayout {
                        orientation: LayoutOrientation.TopToBottom
                    }
                    Label {
                        text: backend.i18n.sharePrefix + backend.pendingShareLabel
                        textFormat: TextFormat.Plain
                        textStyle {
                            fontSize: FontSize.XSmall
                            fontWeight: FontWeight.Bold
                            color: Color.create(backend.primaryText)
                        }
                    }
                    Label {
                        text: backend.i18n.shareToChat
                        textStyle {
                            fontSize: FontSize.XXSmall
                            color: Color.create(backend.secondaryText)
                        }
                    }
                }

                Container {
                    leftPadding: ui.du(1.0)
                    verticalAlignment: VerticalAlignment.Center
                    Button {
                        text: backend.i18n.cancel
                        focusPolicy: FocusPolicy.None
                        onClicked: {
                            backend.clearPendingShare();
                        }
                    }
                }
            }

            Container {
                visible: rootPage.searchOpen && backend.loggedIn
                horizontalAlignment: HorizontalAlignment.Fill
                background: Color.create(backend.surfaceBg)
                leftPadding: ui.du(1.5)
                rightPadding: ui.du(0.8)
                topPadding: ui.du(1)
                bottomPadding: ui.du(1)
                layout: StackLayout {
                    orientation: LayoutOrientation.LeftToRight
                }

                TextField {
                    id: searchField
                    hintText: backend.i18n.searchHint
                    verticalAlignment: VerticalAlignment.Center
                    layoutProperties: StackLayoutProperties {
                        spaceQuota: 1
                    }
                    input {
                        submitKey: SubmitKey.Search
                        flags: TextInputFlag.AutoCorrectionOff | TextInputFlag.PredictionOff
                    }
                    onTextChanging: {
                        backend.setThreadFilter(text);
                    }
                }

                Container {
                    preferredWidth: ui.du(6.5)
                    preferredHeight: ui.du(6.5)
                    leftMargin: ui.du(0.6)
                    verticalAlignment: VerticalAlignment.Center
                    layout: DockLayout {}
                    gestureHandlers: [
                        TapHandler {
                            onTapped: {
                                rootPage.toggleSearch();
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
                            color: Color.create(backend.secondaryText)
                        }
                    }
                }
            }

            // Option 4A Welcome screen with direct Sign in & Cookies buttons
            Container {
                visible: backend.daemonReady && !backend.loggedIn
                horizontalAlignment: HorizontalAlignment.Fill
                layoutProperties: StackLayoutProperties {
                    spaceQuota: 1
                }
                leftPadding: ui.du(4)
                rightPadding: ui.du(4)
                layout: DockLayout {
                }

                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Center
                    layout: StackLayout {
                        orientation: LayoutOrientation.TopToBottom
                    }

                    ImageView {
                        imageSource: "asset:///icons/logo.png"
                        loadEffect: ImageViewLoadEffect.None
                        horizontalAlignment: HorizontalAlignment.Center
                        preferredWidth: ui.du(12)
                        preferredHeight: ui.du(12)
                    }

                    Label {
                        topMargin: ui.du(1.8)
                        text: "MessengerX"
                        horizontalAlignment: HorizontalAlignment.Center
                        textStyle {
                            fontSize: FontSize.XLarge
                            fontWeight: FontWeight.Bold
                            color: Color.create(backend.primaryText)
                        }
                    }

                    Label {
                        topMargin: ui.du(0.8)
                        text: backend.i18n.welcomeDesc
                        multiline: true
                        horizontalAlignment: HorizontalAlignment.Center
                        textStyle {
                            fontSize: FontSize.Small
                            color: Color.create(backend.secondaryText)
                            textAlign: TextAlign.Center
                        }
                    }

                    Container {
                        visible: backend.lastError.length > 0
                        horizontalAlignment: HorizontalAlignment.Fill
                        topMargin: ui.du(1.6)
                        leftPadding: ui.du(1.5)
                        rightPadding: ui.du(1.5)
                        topPadding: ui.du(0.9)
                        bottomPadding: ui.du(0.9)
                        background: Color.create(backend.lightMode ? "#FEE2E2" : "#3D1515")
                        Label {
                            text: backend.lastError
                            multiline: true
                            textStyle {
                                fontSize: FontSize.XSmall
                                color: Color.create(backend.lightMode ? "#B91C1C" : "#FF9E9E")
                            }
                        }
                    }

                    Container {
                        topPadding: ui.du(2.5)
                        horizontalAlignment: HorizontalAlignment.Fill
                        Button {
                            horizontalAlignment: HorizontalAlignment.Fill
                            text: backend.i18n.signIn
                            appearance: ControlAppearance.Primary
                            onClicked: {
                                rootPage.openLogin("native");
                            }
                        }
                    }

                    Container {
                        topPadding: ui.du(1.0)
                        horizontalAlignment: HorizontalAlignment.Fill
                        Button {
                            horizontalAlignment: HorizontalAlignment.Fill
                            text: backend.i18n.signInCookies
                            onClicked: {
                                rootPage.openLogin("cookies");
                            }
                        }
                    }
                }
            }

            // Option 1A Chats list
            Container {
                visible: backend.loggedIn
                horizontalAlignment: HorizontalAlignment.Fill
                layoutProperties: StackLayoutProperties {
                    spaceQuota: 1
                }
                layout: StackLayout {
                    orientation: LayoutOrientation.TopToBottom
                }

                ScrollView {
                    visible: !rootPage.searchOpen && !rootPage.bulkSelectMode
                    scrollRole: ScrollRole.None
                    scrollViewProperties.scrollMode: ScrollMode.Horizontal
                    horizontalAlignment: HorizontalAlignment.Fill

                    Container {
                        background: Color.create(backend.pageBg)
                        leftPadding: ui.du(1.4)
                        rightPadding: ui.du(1.4)
                        topPadding: ui.du(0.7)
                        bottomPadding: ui.du(0.7)
                        layout: StackLayout {
                            orientation: LayoutOrientation.LeftToRight
                        }

                        Container {
                            rightMargin: ui.du(0.8)
                            layout: DockLayout {
                            }
                            gestureHandlers: [
                                TapHandler {
                                    onTapped: {
                                        backend.setShowUnreadOnly(false);
                                        backend.setShowRequests(false);
                                        backend.setShowArchived(false);
                                    }
                                }
                            ]
                            ImageView {
                                imageSource: "asset:///icons/bubble.amd"
                                filterColor: Color.create((!backend.showUnreadOnly && !backend.showRequests && !backend.showArchived) ? "#0084FF" : (backend.lightMode ? "#E5E7EB" : "#242526"))
                                loadEffect: ImageViewLoadEffect.None
                                horizontalAlignment: HorizontalAlignment.Fill
                                verticalAlignment: VerticalAlignment.Fill
                            }
                            Container {
                                leftPadding: ui.du(1.5)
                                rightPadding: ui.du(1.5)
                                topPadding: ui.du(0.65)
                                bottomPadding: ui.du(0.65)
                                Label {
                                    text: backend.i18n.filterAll
                                    textStyle {
                                        fontSize: FontSize.XSmall
                                        fontWeight: FontWeight.Bold
                                        color: Color.create((!backend.showUnreadOnly && !backend.showRequests && !backend.showArchived) ? "#FFFFFF" : backend.primaryText)
                                    }
                                }
                            }
                        }

                        Container {
                            rightMargin: ui.du(0.8)
                            layout: DockLayout {
                            }
                            gestureHandlers: [
                                TapHandler {
                                    onTapped: {
                                        backend.setShowUnreadOnly(true);
                                    }
                                }
                            ]
                            ImageView {
                                imageSource: "asset:///icons/bubble.amd"
                                filterColor: Color.create(backend.showUnreadOnly ? "#0084FF" : (backend.lightMode ? "#E5E7EB" : "#242526"))
                                loadEffect: ImageViewLoadEffect.None
                                horizontalAlignment: HorizontalAlignment.Fill
                                verticalAlignment: VerticalAlignment.Fill
                            }
                            Container {
                                leftPadding: ui.du(1.5)
                                rightPadding: ui.du(1.5)
                                topPadding: ui.du(0.65)
                                bottomPadding: ui.du(0.65)
                                Label {
                                    text: backend.unreadTotal > 0 ? (backend.i18n.filterUnread + " (" + backend.unreadTotal + ")") : backend.i18n.filterUnread
                                    textStyle {
                                        fontSize: FontSize.XSmall
                                        fontWeight: FontWeight.Bold
                                        color: Color.create(backend.showUnreadOnly ? "#FFFFFF" : backend.primaryText)
                                    }
                                }
                            }
                        }

                        Container {
                            visible: backend.requestsCount > 0 || backend.showRequests
                            rightMargin: ui.du(0.8)
                            layout: DockLayout {
                            }
                            gestureHandlers: [
                                TapHandler {
                                    onTapped: {
                                        backend.setShowRequests(true);
                                    }
                                }
                            ]
                            ImageView {
                                imageSource: "asset:///icons/bubble.amd"
                                filterColor: Color.create(backend.showRequests ? "#0084FF" : (backend.lightMode ? "#E5E7EB" : "#242526"))
                                loadEffect: ImageViewLoadEffect.None
                                horizontalAlignment: HorizontalAlignment.Fill
                                verticalAlignment: VerticalAlignment.Fill
                            }
                            Container {
                                leftPadding: ui.du(1.5)
                                rightPadding: ui.du(1.5)
                                topPadding: ui.du(0.65)
                                bottomPadding: ui.du(0.65)
                                Label {
                                    text: backend.requestsCount > 0 ? (backend.i18n.messageRequests + " (" + backend.requestsCount + ")") : backend.i18n.messageRequests
                                    textStyle {
                                        fontSize: FontSize.XSmall
                                        fontWeight: FontWeight.Bold
                                        color: Color.create(backend.showRequests ? "#FFFFFF" : backend.primaryText)
                                    }
                                }
                            }
                        }

                        Container {
                            visible: backend.archivedCount > 0 || backend.showArchived
                            layout: DockLayout {
                            }
                            gestureHandlers: [
                                TapHandler {
                                    onTapped: {
                                        backend.setShowArchived(true);
                                    }
                                }
                            ]
                            ImageView {
                                imageSource: "asset:///icons/bubble.amd"
                                filterColor: Color.create(backend.showArchived ? "#0084FF" : (backend.lightMode ? "#E5E7EB" : "#242526"))
                                loadEffect: ImageViewLoadEffect.None
                                horizontalAlignment: HorizontalAlignment.Fill
                                verticalAlignment: VerticalAlignment.Fill
                            }
                            Container {
                                leftPadding: ui.du(1.5)
                                rightPadding: ui.du(1.5)
                                topPadding: ui.du(0.65)
                                bottomPadding: ui.du(0.65)
                                Label {
                                    text: backend.i18n.archivedChats
                                    textStyle {
                                        fontSize: FontSize.XSmall
                                        fontWeight: FontWeight.Bold
                                        color: Color.create(backend.showArchived ? "#FFFFFF" : backend.primaryText)
                                    }
                                }
                            }
                        }
                    }
                }

                Container {
                    visible: backend.showArchived
                    horizontalAlignment: HorizontalAlignment.Fill
                    background: Color.create(backend.surfaceBg)
                    leftPadding: ui.du(1.8)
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
                        text: backend.i18n.archivedChats
                        textStyle {
                            fontSize: FontSize.Small
                            fontWeight: FontWeight.Bold
                            color: Color.create(backend.primaryText)
                        }
                    }
                    Button {
                        text: backend.i18n.back
                        focusPolicy: FocusPolicy.None
                        onClicked: {
                            backend.setShowArchived(false);
                        }
                    }
                }

                Container {
                    visible: backend.showRequests
                    horizontalAlignment: HorizontalAlignment.Fill
                    background: Color.create(backend.surfaceBg)
                    leftPadding: ui.du(1.8)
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
                        text: backend.i18n.back
                        focusPolicy: FocusPolicy.None
                        onClicked: {
                            backend.setShowRequests(false);
                        }
                    }
                }

                Container {
                    visible: rootPage.bulkSelectMode
                    horizontalAlignment: HorizontalAlignment.Fill
                    background: Color.create(backend.pageBg)
                    layout: StackLayout {
                        orientation: LayoutOrientation.TopToBottom
                    }
                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        leftPadding: ui.du(1.4)
                        rightPadding: ui.du(1.4)
                        topPadding: ui.du(0.75)
                        bottomPadding: ui.du(0.75)
                        layout: StackLayout {
                            orientation: LayoutOrientation.LeftToRight
                        }
                        Label {
                            verticalAlignment: VerticalAlignment.Center
                            layoutProperties: StackLayoutProperties {
                                spaceQuota: 1
                            }
                            text: "" + rootPage.bulkSelectedCount
                            topMargin: 0
                            bottomMargin: 0
                            textStyle {
                                fontSize: FontSize.Small
                                fontWeight: FontWeight.Bold
                                color: Color.create("#0084FF")
                            }
                        }
                        Container {
                            rightMargin: ui.du(0.6)
                            leftPadding: ui.du(1.0)
                            rightPadding: ui.du(1.0)
                            topPadding: ui.du(0.5)
                            bottomPadding: ui.du(0.5)
                            verticalAlignment: VerticalAlignment.Center
                            background: Color.create(backend.surfaceBg)
                            opacity: rootPage.bulkSelectedCount > 0 ? 1.0 : 0.4
                            gestureHandlers: [
                                TapHandler {
                                    onTapped: {
                                        if (rootPage.bulkSelectedCount > 0) {
                                            backend.bulkArchiveThreads(rootPage.selectedThreadIds(), !backend.showArchived);
                                            rootPage.exitBulkSelect();
                                        }
                                    }
                                }
                            ]
                            Label {
                                text: backend.showArchived ? backend.i18n.unarchive : backend.i18n.archive
                                topMargin: 0
                                bottomMargin: 0
                                textStyle {
                                    fontSize: FontSize.XXSmall
                                    color: Color.create(backend.primaryText)
                                }
                            }
                        }
                        Container {
                            rightMargin: ui.du(0.6)
                            leftPadding: ui.du(1.0)
                            rightPadding: ui.du(1.0)
                            topPadding: ui.du(0.5)
                            bottomPadding: ui.du(0.5)
                            verticalAlignment: VerticalAlignment.Center
                            background: Color.create("#0084FF")
                            opacity: rootPage.bulkSelectedCount > 0 ? 1.0 : 0.4
                            gestureHandlers: [
                                TapHandler {
                                    onTapped: {
                                        if (rootPage.bulkSelectedCount > 0) {
                                            var ids = rootPage.selectedThreadIds();
                                            if (rootPage.bulkHasUnread) {
                                                backend.bulkMarkReadThreads(ids);
                                            } else {
                                                for (var i = 0; i < ids.length; ++i) {
                                                    backend.markThreadUnread(ids[i]);
                                                }
                                            }
                                            rootPage.exitBulkSelect();
                                        }
                                    }
                                }
                            ]
                            Label {
                                text: (rootPage.bulkSelectedCount == 0 || rootPage.bulkHasUnread) ? backend.i18n.markRead : backend.i18n.markUnread
                                topMargin: 0
                                bottomMargin: 0
                                textStyle {
                                    fontSize: FontSize.XXSmall
                                    fontWeight: FontWeight.Bold
                                    color: Color.White
                                }
                            }
                        }
                        Container {
                            rightMargin: ui.du(0.3)
                            leftPadding: ui.du(0.7)
                            rightPadding: ui.du(0.7)
                            topPadding: ui.du(0.5)
                            bottomPadding: ui.du(0.5)
                            verticalAlignment: VerticalAlignment.Center
                            gestureHandlers: [
                                TapHandler {
                                    onTapped: {
                                        rootPage.toggleSelectAllThreads();
                                    }
                                }
                            ]
                            Label {
                                text: backend.i18n.selectAll
                                topMargin: 0
                                bottomMargin: 0
                                textStyle {
                                    fontSize: FontSize.XXSmall
                                    fontWeight: FontWeight.Bold
                                    color: Color.create("#0084FF")
                                }
                            }
                        }
                        Container {
                            leftPadding: ui.du(0.6)
                            rightPadding: ui.du(0.6)
                            topPadding: ui.du(0.5)
                            bottomPadding: ui.du(0.5)
                            verticalAlignment: VerticalAlignment.Center
                            gestureHandlers: [
                                TapHandler {
                                    onTapped: {
                                        rootPage.exitBulkSelect();
                                    }
                                }
                            ]
                            Label {
                                text: backend.i18n.cancel
                                topMargin: 0
                                bottomMargin: 0
                                textStyle {
                                    fontSize: FontSize.XXSmall
                                    color: Color.create(backend.secondaryText)
                                }
                            }
                        }
                    }
                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        preferredHeight: ui.px(1)
                        background: Color.create(backend.dividerColor)
                    }
                }

                ListView {
                    id: threadList
                    property variant emojiStyle: nav.emojiStyle
                    property bool bulkSelectMode: rootPage.bulkSelectMode
                    scrollRole: ScrollRole.Main
                    horizontalAlignment: HorizontalAlignment.Fill
                    layoutProperties: StackLayoutProperties {
                        spaceQuota: 1
                    }
                    dataModel: backend.threadsModel

                    function toggleArchive(tid) {
                        backend.toggleArchiveThread(tid);
                    }

                    function togglePin(tid) {
                        backend.togglePinThread(tid);
                    }

                    function acceptRequest(tid) {
                        backend.acceptMessageRequest(tid);
                    }

                    function toggleReadState(tid, isUnread) {
                        if (isUnread) {
                            backend.bulkMarkReadThreads([tid]);
                        } else {
                            backend.markThreadUnread(tid);
                        }
                    }

                    function confirmDeleteThread(tid, tname) {
                        rootPage.pendingDeleteThreadId = tid;
                        deleteChatDialog.title = tname || backend.i18n.deleteChat;
                        deleteChatDialog.show();
                    }

                    function startBulkSelect(indexPath) {
                        rootPage.enterBulkSelect(indexPath);
                    }

                    onSelectionChanged: {
                        rootPage.syncBulkSelectionState();
                    }

                    onTouch: {
                        if (event.isDown() && rootPage.searchOpen) {
                            searchField.loseFocus();
                        }
                    }

                    listItemComponents: [
                        ListItemComponent {
                            type: ""
                            Container {
                                id: threadRow
                                horizontalAlignment: HorizontalAlignment.Fill
                                minHeight: backend.compactMode ? ui.du(9.4) : ui.du(15.6)
                                background: (threadRow.ListItem.view && threadRow.ListItem.view.bulkSelectMode && threadRow.ListItem.selected) ? Color.create(backend.lightMode ? "#DBEAFE" : "#172554") : Color.Transparent
                                layout: DockLayout {
                                }
                                contextActions: [
                                    ActionSet {
                                        title: ListItemData.name || ""
                                        actions: [
                                            ActionItem {
                                                title: backend.i18n.selectItems
                                                imageSource: "asset:///icons/ic_select.png"
                                                enabled: !ListItemData.is_community_folder
                                                onTriggered: {
                                                    threadRow.ListItem.view.startBulkSelect(threadRow.ListItem.indexPath);
                                                }
                                            },
                                            ActionItem {
                                                title: ListItemData.pinned ? backend.i18n.unpin : backend.i18n.pin
                                                imageSource: "asset:///icons/ic_pin.png"
                                                enabled: !ListItemData.is_community_folder
                                                onTriggered: {
                                                    threadRow.ListItem.view.togglePin(ListItemData.id);
                                                }
                                            },
                                            ActionItem {
                                                title: ListItemData.archived ? backend.i18n.unarchive : backend.i18n.archive
                                                imageSource: "asset:///icons/ic_archive.png"
                                                enabled: !ListItemData.is_community_folder
                                                onTriggered: {
                                                    threadRow.ListItem.view.toggleArchive(ListItemData.id);
                                                }
                                            },
                                            ActionItem {
                                                title: backend.i18n.acceptRequest
                                                imageSource: "asset:///icons/ic_send.png"
                                                enabled: !!ListItemData.is_request && !ListItemData.is_community_folder
                                                onTriggered: {
                                                    threadRow.ListItem.view.acceptRequest(ListItemData.id);
                                                }
                                            },
                                            ActionItem {
                                                title: ListItemData.unread_count > 0 ? backend.i18n.markRead : backend.i18n.markUnread
                                                imageSource: "asset:///icons/ic_unread.png"
                                                enabled: !ListItemData.is_community_folder
                                                onTriggered: {
                                                    threadRow.ListItem.view.toggleReadState(ListItemData.id, ListItemData.unread_count > 0);
                                                }
                                            },
                                            ActionItem {
                                                title: backend.i18n.deleteChat
                                                imageSource: "asset:///icons/ic_unsend.png"
                                                enabled: !ListItemData.is_community_folder
                                                onTriggered: {
                                                    threadRow.ListItem.view.confirmDeleteThread(ListItemData.id, ListItemData.name || "");
                                                }
                                            }
                                        ]
                                    }
                                ]

                                Container {
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    verticalAlignment: VerticalAlignment.Fill
                                    leftPadding: backend.compactMode ? ui.du(1.4) : ui.du(2.0)
                                    rightPadding: backend.compactMode ? ui.du(1.4) : ui.du(2.0)
                                    layout: StackLayout {
                                        orientation: LayoutOrientation.LeftToRight
                                    }

                                    Container {
                                        preferredWidth: backend.compactMode ? ui.du(6.8) : ui.du(10.2)
                                        preferredHeight: backend.compactMode ? ui.du(6.8) : ui.du(10.2)
                                        minWidth: backend.compactMode ? ui.du(6.8) : ui.du(10.2)
                                        minHeight: backend.compactMode ? ui.du(6.8) : ui.du(10.2)
                                        leftPadding: backend.bbmStyle ? ui.px(2) : 0
                                        rightPadding: backend.bbmStyle ? ui.px(2) : 0
                                        topPadding: backend.bbmStyle ? ui.px(2) : 0
                                        bottomPadding: backend.bbmStyle ? ui.px(2) : 0
                                        background: backend.bbmStyle ? Color.create(backend.lightMode ? "#9CA3AF" : "#4B5563") : Color.Transparent
                                        verticalAlignment: VerticalAlignment.Center
                                        layout: DockLayout {
                                        }

                                        Container {
                                            visible: !ListItemData.avatar_url || ListItemData.avatar_url.length == 0
                                            horizontalAlignment: HorizontalAlignment.Fill
                                            verticalAlignment: VerticalAlignment.Fill
                                            background: backend.bbmStyle ? Color.create(ListItemData.avatar_bg || "#0084FF") : Color.Transparent
                                            layout: DockLayout {
                                            }
                                            ImageView {
                                                visible: !backend.bbmStyle
                                                imageSource: "asset:///icons/circle.png"
                                                filterColor: ListItemData.avatar_bg ? Color.create(ListItemData.avatar_bg) : Color.create("#0084FF")
                                                loadEffect: ImageViewLoadEffect.None
                                                horizontalAlignment: HorizontalAlignment.Fill
                                                verticalAlignment: VerticalAlignment.Fill
                                            }
                                            Label {
                                                horizontalAlignment: HorizontalAlignment.Center
                                                verticalAlignment: VerticalAlignment.Center
                                                text: ListItemData.initials
                                                textStyle {
                                                    fontSize: backend.compactMode ? FontSize.Medium : FontSize.XLarge
                                                    fontWeight: FontWeight.Bold
                                                    color: Color.White
                                                }
                                            }
                                        }

                                        Container {
                                            visible: ListItemData.avatar_url && ListItemData.avatar_url.length > 0
                                            horizontalAlignment: HorizontalAlignment.Fill
                                            verticalAlignment: VerticalAlignment.Fill
                                            clipContentToBounds: backend.bbmStyle
                                            layout: DockLayout {
                                            }
                                            ImageView {
                                                imageSource: ListItemData.avatar_url
                                                loadEffect: ImageViewLoadEffect.None
                                                scalingMethod: backend.bbmStyle ? ScalingMethod.AspectFill : ScalingMethod.AspectFit
                                                horizontalAlignment: HorizontalAlignment.Fill
                                                verticalAlignment: VerticalAlignment.Fill
                                            }
                                        }

                                        ImageView {
                                            visible: backend.lightMode && !backend.bbmStyle
                                            imageSource: "asset:///icons/avatar_ring.png"
                                            filterColor: Color.create("#D1D5DB")
                                            loadEffect: ImageViewLoadEffect.None
                                            horizontalAlignment: HorizontalAlignment.Fill
                                            verticalAlignment: VerticalAlignment.Fill
                                        }

                                        Container {
                                            visible: ListItemData.online && !backend.bbmStyle
                                            horizontalAlignment: HorizontalAlignment.Right
                                            verticalAlignment: VerticalAlignment.Bottom
                                            preferredWidth: backend.compactMode ? ui.du(2.0) : ui.du(2.8)
                                            preferredHeight: backend.compactMode ? ui.du(2.0) : ui.du(2.8)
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
                                                preferredWidth: backend.compactMode ? ui.du(1.4) : ui.du(1.9)
                                                preferredHeight: backend.compactMode ? ui.du(1.4) : ui.du(1.9)
                                                horizontalAlignment: HorizontalAlignment.Center
                                                verticalAlignment: VerticalAlignment.Center
                                            }
                                        }
                                    }

                                    Container {
                                        leftMargin: backend.compactMode ? ui.du(1.4) : ui.du(1.8)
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
                                                text: ListItemData.name || ""
                                                multiline: false
                                                topMargin: 0
                                                bottomMargin: 0
                                                rightMargin: ui.du(0.6)
                                                verticalAlignment: VerticalAlignment.Center
                                                layoutProperties: StackLayoutProperties {
                                                    spaceQuota: 1
                                                }
                                                textStyle {
                                                    base: threadRow.ListItem.view ? threadRow.ListItem.view.emojiStyle : SystemDefaults.TextStyles.BodyText
                                                    fontSize: FontSize.PercentageValue
                                                    fontSizeValue: backend.menuFontPercent * (backend.compactMode ? 0.85 : 1)
                                                    fontWeight: ListItemData.unread_count > 0 ? FontWeight.Bold : FontWeight.Normal
                                                    color: Color.create(backend.primaryText)
                                                }
                                            }

                                            ImageView {
                                                visible: !!ListItemData.pinned
                                                imageSource: "asset:///icons/ic_pin_vertical.png"
                                                filterColor: Color.create(backend.secondaryText)
                                                loadEffect: ImageViewLoadEffect.None
                                                preferredWidth: backend.compactMode ? ui.du(2.1) : ui.du(2.4)
                                                preferredHeight: backend.compactMode ? ui.du(2.1) : ui.du(2.4)
                                                rightMargin: ui.du(0.6)
                                                verticalAlignment: VerticalAlignment.Center
                                            }

                                            Container {
                                                visible: !!ListItemData.is_community
                                                rightMargin: ui.du(0.6)
                                                leftPadding: ui.du(0.6)
                                                rightPadding: ui.du(0.6)
                                                topPadding: ui.du(0.15)
                                                bottomPadding: ui.du(0.15)
                                                verticalAlignment: VerticalAlignment.Center
                                                background: Color.create(backend.lightMode ? "#DBEAFE" : "#1E3A8A")
                                                Label {
                                                    text: ListItemData.is_community_folder ? (backend.i18n.communityBadge + " \u00B7 " + ListItemData.sub_count) : backend.i18n.communityBadge
                                                    topMargin: 0
                                                    bottomMargin: 0
                                                    textStyle {
                                                        fontSize: FontSize.XXSmall
                                                        fontWeight: FontWeight.Bold
                                                        color: Color.create(backend.lightMode ? "#1D4ED8" : "#93C5FD")
                                                    }
                                                }
                                            }

                                            Container {
                                                visible: ListItemData.encrypted
                                                rightMargin: ui.du(0.6)
                                                verticalAlignment: VerticalAlignment.Center
                                                ImageView {
                                                    imageSource: "asset:///icons/ic_lock.png"
                                                    filterColor: Color.create(backend.secondaryText)
                                                    loadEffect: ImageViewLoadEffect.None
                                                    preferredWidth: ui.du(2.2)
                                                    preferredHeight: ui.du(2.2)
                                                }
                                            }

                                            Label {
                                                text: ListItemData.timeLabel
                                                topMargin: 0
                                                bottomMargin: 0
                                                verticalAlignment: VerticalAlignment.Center
                                                textStyle {
                                                    base: SystemDefaults.TextStyles.SubtitleText
                                                    fontSize: backend.compactMode ? FontSize.XXSmall : FontSize.XSmall
                                                    fontWeight: ListItemData.unread_count > 0 ? FontWeight.Bold : FontWeight.Normal
                                                    color: ListItemData.unread_count > 0 ? Color.create("#0084FF") : Color.create(backend.secondaryText)
                                                }
                                            }
                                        }

                                        Container {
                                            topMargin: backend.compactMode ? ui.du(0.25) : ui.du(1.1)
                                            horizontalAlignment: HorizontalAlignment.Fill
                                            layout: StackLayout {
                                                orientation: LayoutOrientation.LeftToRight
                                            }

                                            // Inline BBM D/R badge before snippet when last message is from me
                                            Container {
                                                visible: backend.bbmStyle && !!ListItemData.last_is_self && ListItemData.bbm_receipt_code && ListItemData.bbm_receipt_code.length > 0
                                                rightMargin: ui.du(0.65)
                                                verticalAlignment: VerticalAlignment.Center
                                                minWidth: ui.du(2.3)
                                                minHeight: ui.du(2.3)
                                                preferredWidth: ui.du(2.3)
                                                preferredHeight: ui.du(2.3)
                                                background: Color.create(ListItemData.bbm_receipt_code === "R" ? "#65B92D" : "#6B7280")
                                                layout: DockLayout {
                                                }
                                                Label {
                                                    text: ListItemData.bbm_receipt_code || ""
                                                    horizontalAlignment: HorizontalAlignment.Fill
                                                    verticalAlignment: VerticalAlignment.Center
                                                    topMargin: 0
                                                    bottomMargin: 0
                                                    leftMargin: 0
                                                    rightMargin: 0
                                                    textStyle {
                                                        fontSize: FontSize.XXSmall
                                                        fontWeight: FontWeight.Bold
                                                        textAlign: TextAlign.Center
                                                        color: Color.White
                                                    }
                                                }
                                            }

                                            // Inline BBM green online dot before snippet when last message is from peer and peer is online
                                            ImageView {
                                                visible: backend.bbmStyle && !ListItemData.last_is_self && !!ListItemData.online
                                                imageSource: "asset:///icons/circle.png"
                                                filterColor: Color.create("#22C55E")
                                                loadEffect: ImageViewLoadEffect.None
                                                preferredWidth: ui.du(1.5)
                                                preferredHeight: ui.du(1.5)
                                                rightMargin: ui.du(0.65)
                                                verticalAlignment: VerticalAlignment.Center
                                            }

                                            Label {
                                                text: ListItemData.snippet
                                                textFormat: TextFormat.Plain
                                                multiline: false
                                                topMargin: 0
                                                bottomMargin: 0
                                                verticalAlignment: VerticalAlignment.Center
                                                layoutProperties: StackLayoutProperties {
                                                    spaceQuota: 1
                                                }
                                                textStyle {
                                                    base: threadRow.ListItem.view ? threadRow.ListItem.view.emojiStyle : SystemDefaults.TextStyles.BodyText
                                                    fontSize: FontSize.PercentageValue
                                                    fontSizeValue: backend.menuFontPercent * (backend.compactMode ? 0.75 : 0.85)
                                                    fontWeight: ((ListItemData.unread_count > 0 || !!ListItemData.has_draft) && !ListItemData.snippet_has_emoji) ? FontWeight.Bold : FontWeight.Normal
                                                    color: ListItemData.has_draft ? Color.create("#EF4444") : (ListItemData.unread_count > 0 ? Color.create(backend.primaryText) : Color.create(backend.secondaryText))
                                                }
                                            }

                                            Container {
                                                visible: ListItemData.unread_label && ListItemData.unread_label.length > 0
                                                leftMargin: ui.du(0.8)
                                                verticalAlignment: VerticalAlignment.Center
                                                preferredWidth: (ListItemData.unread_label && ListItemData.unread_label.length > 2) ? ui.du(6.0) : ((ListItemData.unread_label && ListItemData.unread_label.length > 1) ? ui.du(5.2) : ui.du(4.2))
                                                preferredHeight: ui.du(4.2)
                                                layout: DockLayout {
                                                }
                                                ImageView {
                                                    imageSource: (ListItemData.unread_label && ListItemData.unread_label.length > 1) ? "asset:///icons/bubble.amd" : "asset:///icons/circle.png"
                                                    filterColor: Color.create("#0084FF")
                                                    loadEffect: ImageViewLoadEffect.None
                                                    horizontalAlignment: HorizontalAlignment.Fill
                                                    verticalAlignment: VerticalAlignment.Fill
                                                }
                                                Label {
                                                    text: ListItemData.unread_label
                                                    horizontalAlignment: HorizontalAlignment.Center
                                                    verticalAlignment: VerticalAlignment.Center
                                                    topMargin: 0
                                                    bottomMargin: 0
                                                    leftMargin: 0
                                                    rightMargin: 0
                                                    textStyle {
                                                        fontSize: FontSize.XSmall
                                                        fontWeight: FontWeight.Bold
                                                        textAlign: TextAlign.Center
                                                        color: Color.White
                                                    }
                                                }
                                            }
                                        }
                                    }

                                    Container {
                                        visible: threadRow.ListItem.view && threadRow.ListItem.view.bulkSelectMode && threadRow.ListItem.selected
                                        preferredWidth: ui.du(4.2)
                                        preferredHeight: ui.du(4.2)
                                        leftMargin: ui.du(1.2)
                                        verticalAlignment: VerticalAlignment.Center
                                        layout: DockLayout {
                                        }
                                        ImageView {
                                            imageSource: "asset:///icons/circle.png"
                                            filterColor: Color.create("#0084FF")
                                            loadEffect: ImageViewLoadEffect.None
                                            horizontalAlignment: HorizontalAlignment.Fill
                                            verticalAlignment: VerticalAlignment.Fill
                                        }
                                        Label {
                                            text: "\u2713"
                                            horizontalAlignment: HorizontalAlignment.Center
                                            verticalAlignment: VerticalAlignment.Center
                                            topMargin: 0
                                            bottomMargin: 0
                                            textStyle {
                                                fontSize: FontSize.XSmall
                                                fontWeight: FontWeight.Bold
                                                color: Color.White
                                            }
                                        }
                                    }
                                }

                                Container {
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    verticalAlignment: VerticalAlignment.Bottom
                                    leftMargin: backend.compactMode ? ui.du(9.6) : ui.du(14.0)
                                    rightMargin: backend.compactMode ? ui.du(1.4) : ui.du(2.0)
                                    preferredHeight: ui.px(1)
                                    background: Color.create(backend.dividerColor)
                                }
                            }
                        }
                    ]

                    onTriggered: {
                        var item = dataModel.data(indexPath);
                        if (rootPage.bulkSelectMode) {
                            if (item && item.is_community_folder) {
                                return;
                            }
                            threadList.toggleSelection(indexPath);
                            return;
                        }
                        if (item) {
                            if (item.is_community_folder) {
                                backend.openCommunity(item.community_id, item.name);
                                var cpage = communityPageDef.createObject();
                                cpage.emojiStyle = nav.emojiStyle;
                                cpage.boundCommunityId = item.community_id;
                                cpage.openThreadRequested.connect(rootPage.openSubThread);
                                nav.push(cpage);
                                return;
                            }
                            if (item.id == "156025504001094") {
                                rootPage.openMetaAI();
                                return;
                            }
                            backend.openThread(item.id, item.name, item.encrypted);
                            var page = rootPage.acquireChatPage(item.id);
                            nav.push(page);
                            if (backend.pendingShareLabel.length > 0) {
                                backend.sendPendingShareToActiveThread();
                            }
                        }
                    }
                }
            }
        }

        actions: [
            ActionItem {
                title: backend.i18n.metaAI
                imageSource: "asset:///icons/ic_meta_ai.png"
                ActionBar.placement: ActionBarPlacement.OnBar
                enabled: backend.loggedIn
                onTriggered: {
                    rootPage.openMetaAI();
                }
            },
            ActionItem {
                title: backend.i18n.search
                imageSource: "asset:///icons/ic_search.png"
                ActionBar.placement: ActionBarPlacement.Signature
                enabled: backend.loggedIn
                onTriggered: {
                    rootPage.toggleSearch();
                }
            },
            ActionItem {
                title: backend.i18n.newChat
                imageSource: "asset:///icons/ic_send.png"
                ActionBar.placement: ActionBarPlacement.OnBar
                enabled: backend.loggedIn
                onTriggered: {
                    rootPage.openNewChat();
                }
            },
            ActionItem {
                title: backend.i18n.loadMore
                imageSource: "asset:///icons/ic_history.png"
                ActionBar.placement: ActionBarPlacement.InOverflow
                enabled: backend.loggedIn && !backend.busy
                onTriggered: {
                    backend.loadMoreThreads();
                }
            },
            ActionItem {
                title: rootPage.bulkSelectMode ? backend.i18n.cancel : backend.i18n.selectItems
                imageSource: "asset:///icons/ic_select.png"
                ActionBar.placement: ActionBarPlacement.InOverflow
                enabled: backend.loggedIn
                onTriggered: {
                    if (rootPage.bulkSelectMode) {
                        rootPage.exitBulkSelect();
                    } else {
                        rootPage.enterBulkSelect(null);
                    }
                }
            },
            ActionItem {
                title: backend.showRequests ? backend.i18n.chats : (backend.i18n.messageRequests + (backend.requestsCount > 0 ? " (" + backend.requestsCount + ")" : ""))
                imageSource: "asset:///icons/ic_requests.png"
                ActionBar.placement: ActionBarPlacement.InOverflow
                enabled: backend.loggedIn
                onTriggered: {
                    backend.setShowRequests(!backend.showRequests);
                }
            }
        ]
    }
    } // end NavigationPane nav
    } // end Tab chatsTab

    Tab {
        id: peopleStoriesTab
        property int peopleSubFilter: 0
        enabled: backend.loggedIn
        title: backend.i18n.peopleAndStories
        imageSource: "asset:///icons/ic_account.png"

        Page {
            titleBar: TitleBar {
                title: backend.i18n.peopleAndStories
                acceptAction: ActionItem {
                    title: backend.i18n.refresh
                    onTriggered: {
                        if (peopleMainSeg.selectedValue === 1) {
                            backend.loadStories(true);
                        } else {
                            backend.refreshThreads();
                            if (peopleStoriesTab.peopleSubFilter === 0) {
                                backend.searchContacts("");
                            }
                        }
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

                // Main filter: People | Stories
                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    leftPadding: ui.du(1.8)
                    rightPadding: ui.du(1.8)
                    topPadding: ui.du(1.2)
                    bottomPadding: ui.du(1.0)
                    SegmentedControl {
                        id: peopleMainSeg
                        Option {
                            text: backend.i18n.peopleTab
                            value: 0
                            selected: true
                        }
                        Option {
                            text: backend.i18n.storiesFilter
                            value: 1
                        }
                        onSelectedValueChanged: {
                            if (selectedValue === 1) {
                                if (mainTabs.activeTab === peopleStoriesTab && backend.loggedIn) {
                                    if (backend.storiesCount === 0 && !backend.storiesLoading) {
                                        backend.loadStories(false);
                                    } else if (backend.storiesCount > 0) {
                                        backend.resumeStoryPreviews();
                                    }
                                }
                            } else {
                                backend.freezeStories();
                            }
                        }
                    }
                }

                // People section with sub-filters: Active | Friends
                Container {
                    visible: peopleMainSeg.selectedValue === 0
                    layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                    horizontalAlignment: HorizontalAlignment.Fill
                    layout: StackLayout { orientation: LayoutOrientation.TopToBottom }

                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        leftPadding: ui.du(1.8)
                        rightPadding: ui.du(1.8)
                        topPadding: ui.du(0.2)
                        bottomPadding: ui.du(0.8)
                        layout: StackLayout {
                            orientation: LayoutOrientation.LeftToRight
                        }

                        // Quick filter pill: Friends
                        Container {
                            rightMargin: ui.du(0.8)
                            layout: DockLayout {}
                            gestureHandlers: [
                                TapHandler {
                                    onTapped: {
                                        peopleStoriesTab.peopleSubFilter = 0;
                                        if (backend.loggedIn && backend.contactsCount === 0) {
                                            backend.searchContacts("");
                                        }
                                    }
                                }
                            ]
                            ImageView {
                                imageSource: "asset:///icons/bubble.amd"
                                filterColor: Color.create(peopleStoriesTab.peopleSubFilter === 0 ? "#0084FF" : (backend.lightMode ? "#E5E7EB" : "#242526"))
                                loadEffect: ImageViewLoadEffect.None
                                horizontalAlignment: HorizontalAlignment.Fill
                                verticalAlignment: VerticalAlignment.Fill
                            }
                            Container {
                                leftPadding: ui.du(1.5)
                                rightPadding: ui.du(1.5)
                                topPadding: ui.du(0.65)
                                bottomPadding: ui.du(0.65)
                                Label {
                                    text: backend.i18n.friendsFilter
                                    textStyle {
                                        fontSize: FontSize.XSmall
                                        fontWeight: FontWeight.Bold
                                        color: Color.create(peopleStoriesTab.peopleSubFilter === 0 ? "#FFFFFF" : backend.primaryText)
                                    }
                                }
                            }
                        }

                        // Quick filter pill: Active
                        Container {
                            rightMargin: ui.du(0.8)
                            layout: DockLayout {}
                            gestureHandlers: [
                                TapHandler {
                                    onTapped: {
                                        peopleStoriesTab.peopleSubFilter = 1;
                                        rootPage.syncOnlineModel();
                                    }
                                }
                            ]
                            ImageView {
                                imageSource: "asset:///icons/bubble.amd"
                                filterColor: Color.create(peopleStoriesTab.peopleSubFilter === 1 ? "#0084FF" : (backend.lightMode ? "#E5E7EB" : "#242526"))
                                loadEffect: ImageViewLoadEffect.None
                                horizontalAlignment: HorizontalAlignment.Fill
                                verticalAlignment: VerticalAlignment.Fill
                            }
                            Container {
                                leftPadding: ui.du(1.5)
                                rightPadding: ui.du(1.5)
                                topPadding: ui.du(0.65)
                                bottomPadding: ui.du(0.65)
                                Label {
                                    text: backend.i18n.activeNow + (backend.onlineThreads.length > 0 ? (" (" + backend.onlineThreads.length + ")") : "")
                                    textStyle {
                                        fontSize: FontSize.XSmall
                                        fontWeight: FontWeight.Bold
                                        color: Color.create(peopleStoriesTab.peopleSubFilter === 1 ? "#FFFFFF" : backend.primaryText)
                                    }
                                }
                            }
                        }
                    }

                    // Active-only sub-view
                    Container {
                        visible: peopleStoriesTab.peopleSubFilter === 1
                        layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                        horizontalAlignment: HorizontalAlignment.Fill
                        layout: DockLayout {}
                        Label {
                            visible: backend.onlineThreads.length === 0
                            text: backend.i18n.noActivePeople
                            multiline: true
                            horizontalAlignment: HorizontalAlignment.Center
                            verticalAlignment: VerticalAlignment.Center
                            textStyle {
                                fontSize: FontSize.Medium
                                color: Color.create(backend.secondaryText)
                                textAlign: TextAlign.Center
                            }
                        }
                        ListView {
                            property real scaleZ: backend.compactMode ? 1.0 : 1.4
                            scrollRole: ScrollRole.Main
                            horizontalAlignment: HorizontalAlignment.Fill
                            verticalAlignment: VerticalAlignment.Fill
                            dataModel: onlineModel
                            onTriggered: {
                                var item = onlineModel.data(indexPath);
                                if (item && item.id) {
                                    mainTabs.activeTab = chatsTab;
                                    rootPage.openThreadFromNotification("" + item.id, "" + (item.name || ""), !!item.encrypted);
                                }
                            }
                            listItemComponents: [
                                ListItemComponent {
                                    type: ""
                                    Container {
                                        id: activeRow
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                                        Container {
                                            horizontalAlignment: HorizontalAlignment.Fill
                                            leftPadding: ui.du(1.8 * (activeRow.ListItem.view ? activeRow.ListItem.view.scaleZ : 1.0))
                                            rightPadding: ui.du(1.8 * (activeRow.ListItem.view ? activeRow.ListItem.view.scaleZ : 1.0))
                                            topPadding: ui.du(1.0 * (activeRow.ListItem.view ? activeRow.ListItem.view.scaleZ : 1.0))
                                            bottomPadding: ui.du(1.0 * (activeRow.ListItem.view ? activeRow.ListItem.view.scaleZ : 1.0))
                                            layout: StackLayout { orientation: LayoutOrientation.LeftToRight }
                                            Container {
                                                preferredWidth: ui.du(6.0 * (activeRow.ListItem.view ? activeRow.ListItem.view.scaleZ : 1.0))
                                                preferredHeight: ui.du(6.0 * (activeRow.ListItem.view ? activeRow.ListItem.view.scaleZ : 1.0))
                                                rightMargin: ui.du(1.4 * (activeRow.ListItem.view ? activeRow.ListItem.view.scaleZ : 1.0))
                                                leftPadding: backend.bbmStyle ? ui.px(2) : 0
                                                rightPadding: backend.bbmStyle ? ui.px(2) : 0
                                                topPadding: backend.bbmStyle ? ui.px(2) : 0
                                                bottomPadding: backend.bbmStyle ? ui.px(2) : 0
                                                background: backend.bbmStyle ? Color.create(backend.lightMode ? "#9CA3AF" : "#4B5563") : Color.Transparent
                                                verticalAlignment: VerticalAlignment.Center
                                                layout: DockLayout {}
                                                Container {
                                                    visible: !ListItemData.avatar_url || ListItemData.avatar_url.length == 0
                                                    horizontalAlignment: HorizontalAlignment.Fill
                                                    verticalAlignment: VerticalAlignment.Fill
                                                    background: backend.bbmStyle ? Color.create(ListItemData.avatar_bg || "#0084FF") : Color.Transparent
                                                    layout: DockLayout {}
                                                    ImageView {
                                                        visible: !backend.bbmStyle
                                                        imageSource: "asset:///icons/circle.png"
                                                        filterColor: Color.create(ListItemData.avatar_bg || "#0084FF")
                                                        loadEffect: ImageViewLoadEffect.None
                                                        horizontalAlignment: HorizontalAlignment.Fill
                                                        verticalAlignment: VerticalAlignment.Fill
                                                    }
                                                    Label {
                                                        text: ListItemData.initials || "?"
                                                        horizontalAlignment: HorizontalAlignment.Center
                                                        verticalAlignment: VerticalAlignment.Center
                                                        topMargin: 0; bottomMargin: 0
                                                        textStyle { fontSize: FontSize.Medium; fontWeight: FontWeight.Bold; color: Color.White }
                                                    }
                                                }
                                                Container {
                                                    visible: ListItemData.avatar_url && ListItemData.avatar_url.length > 0
                                                    horizontalAlignment: HorizontalAlignment.Fill
                                                    verticalAlignment: VerticalAlignment.Fill
                                                    clipContentToBounds: backend.bbmStyle
                                                    layout: DockLayout {
                                                    }
                                                    ImageView {
                                                        imageSource: ListItemData.avatar_url || ""
                                                        loadEffect: ImageViewLoadEffect.None
                                                        scalingMethod: ScalingMethod.AspectFill
                                                        horizontalAlignment: HorizontalAlignment.Fill
                                                        verticalAlignment: VerticalAlignment.Fill
                                                    }
                                                }
                                                ImageView {
                                                    visible: !backend.bbmStyle
                                                    imageSource: "asset:///icons/circle.png"
                                                    filterColor: Color.create("#22C55E")
                                                    loadEffect: ImageViewLoadEffect.None
                                                    preferredWidth: ui.du(1.8 * (activeRow.ListItem.view ? activeRow.ListItem.view.scaleZ : 1.0))
                                                    preferredHeight: ui.du(1.8 * (activeRow.ListItem.view ? activeRow.ListItem.view.scaleZ : 1.0))
                                                    horizontalAlignment: HorizontalAlignment.Right
                                                    verticalAlignment: VerticalAlignment.Bottom
                                                }
                                            }
                                            Container {
                                                layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                                                verticalAlignment: VerticalAlignment.Center
                                                layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                                                Label {
                                                    text: ListItemData.name || ListItemData.short_name || ""
                                                    textFormat: TextFormat.Plain
                                                    topMargin: 0; bottomMargin: 0
                                                    textStyle {
                                                        fontSize: FontSize.Medium
                                                        fontWeight: FontWeight.Bold
                                                        color: Color.create(backend.primaryText)
                                                    }
                                                }
                                                Label {
                                                    text: backend.i18n.activeNow
                                                    textFormat: TextFormat.Plain
                                                    topMargin: ui.du(0.15); bottomMargin: 0
                                                    textStyle {
                                                        fontSize: FontSize.XSmall
                                                        color: Color.create("#22C55E")
                                                    }
                                                }
                                            }
                                        }
                                        Container {
                                            horizontalAlignment: HorizontalAlignment.Fill
                                            leftPadding: ui.du(9.2 * (activeRow.ListItem.view ? activeRow.ListItem.view.scaleZ : 1.0))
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

                    // Friends sub-view
                    Container {
                        visible: peopleStoriesTab.peopleSubFilter === 0
                        layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                        horizontalAlignment: HorizontalAlignment.Fill
                        layout: DockLayout {}
                        Label {
                            visible: backend.contactsCount === 0
                            text: backend.i18n.noPeopleYet
                            multiline: true
                            horizontalAlignment: HorizontalAlignment.Center
                            verticalAlignment: VerticalAlignment.Center
                            textStyle {
                                fontSize: FontSize.Medium
                                color: Color.create(backend.secondaryText)
                                textAlign: TextAlign.Center
                            }
                        }
                        ListView {
                            property real scaleZ: backend.compactMode ? 1.0 : 1.4
                            scrollRole: ScrollRole.Main
                            horizontalAlignment: HorizontalAlignment.Fill
                            verticalAlignment: VerticalAlignment.Fill
                            dataModel: backend.contactsModel
                            onTriggered: {
                                var item = dataModel.data(indexPath);
                                if (item && !item.is_header && item.id) {
                                    mainTabs.activeTab = chatsTab;
                                    rootPage.openThreadFromNotification("" + item.id, "" + (item.name || ""), false);
                                }
                            }
                            listItemComponents: [
                                ListItemComponent {
                                    type: ""
                                    Container {
                                        id: friendRow
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                                        Container {
                                            visible: !!ListItemData.is_header
                                            horizontalAlignment: HorizontalAlignment.Fill
                                            leftPadding: ui.du(1.8)
                                            rightPadding: ui.du(1.8)
                                            topPadding: ui.du(0.8)
                                            bottomPadding: ui.du(0.8)
                                            background: Color.create(backend.surfaceBg)
                                            Label {
                                                text: ListItemData.header_title || ""
                                                textFormat: TextFormat.Plain
                                                textStyle {
                                                    fontSize: FontSize.XSmall
                                                    fontWeight: FontWeight.Bold
                                                    color: Color.create(backend.secondaryText)
                                                }
                                            }
                                        }
                                        Container {
                                            visible: !ListItemData.is_header
                                            horizontalAlignment: HorizontalAlignment.Fill
                                            layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                                            Container {
                                                horizontalAlignment: HorizontalAlignment.Fill
                                                leftPadding: ui.du(1.8 * (friendRow.ListItem.view ? friendRow.ListItem.view.scaleZ : 1.0))
                                                rightPadding: ui.du(1.8 * (friendRow.ListItem.view ? friendRow.ListItem.view.scaleZ : 1.0))
                                                topPadding: ui.du(1.0 * (friendRow.ListItem.view ? friendRow.ListItem.view.scaleZ : 1.0))
                                                bottomPadding: ui.du(1.0 * (friendRow.ListItem.view ? friendRow.ListItem.view.scaleZ : 1.0))
                                                layout: StackLayout { orientation: LayoutOrientation.LeftToRight }
                                                Container {
                                                    preferredWidth: ui.du(6.0 * (friendRow.ListItem.view ? friendRow.ListItem.view.scaleZ : 1.0))
                                                    preferredHeight: ui.du(6.0 * (friendRow.ListItem.view ? friendRow.ListItem.view.scaleZ : 1.0))
                                                    rightMargin: ui.du(1.4 * (friendRow.ListItem.view ? friendRow.ListItem.view.scaleZ : 1.0))
                                                    leftPadding: backend.bbmStyle ? ui.px(2) : 0
                                                    rightPadding: backend.bbmStyle ? ui.px(2) : 0
                                                    topPadding: backend.bbmStyle ? ui.px(2) : 0
                                                    bottomPadding: backend.bbmStyle ? ui.px(2) : 0
                                                    background: backend.bbmStyle ? Color.create(backend.lightMode ? "#9CA3AF" : "#4B5563") : Color.Transparent
                                                    verticalAlignment: VerticalAlignment.Center
                                                    layout: DockLayout {}
                                                    Container {
                                                        visible: !ListItemData.avatar_url || ListItemData.avatar_url.length == 0
                                                        horizontalAlignment: HorizontalAlignment.Fill
                                                        verticalAlignment: VerticalAlignment.Fill
                                                        background: backend.bbmStyle ? Color.create(ListItemData.avatar_bg || "#0084FF") : Color.Transparent
                                                        layout: DockLayout {}
                                                        ImageView {
                                                            visible: !backend.bbmStyle
                                                            imageSource: "asset:///icons/circle.png"
                                                            filterColor: Color.create(ListItemData.avatar_bg || "#0084FF")
                                                            loadEffect: ImageViewLoadEffect.None
                                                            horizontalAlignment: HorizontalAlignment.Fill
                                                            verticalAlignment: VerticalAlignment.Fill
                                                        }
                                                        Label {
                                                            text: ListItemData.initials || "?"
                                                            horizontalAlignment: HorizontalAlignment.Center
                                                            verticalAlignment: VerticalAlignment.Center
                                                            topMargin: 0; bottomMargin: 0
                                                            textStyle { fontSize: FontSize.Medium; fontWeight: FontWeight.Bold; color: Color.White }
                                                        }
                                                    }
                                                    Container {
                                                        visible: ListItemData.avatar_url && ListItemData.avatar_url.length > 0
                                                        horizontalAlignment: HorizontalAlignment.Fill
                                                        verticalAlignment: VerticalAlignment.Fill
                                                        clipContentToBounds: backend.bbmStyle
                                                        layout: DockLayout {
                                                        }
                                                        ImageView {
                                                            imageSource: ListItemData.avatar_url || ""
                                                            loadEffect: ImageViewLoadEffect.None
                                                            scalingMethod: ScalingMethod.AspectFill
                                                            horizontalAlignment: HorizontalAlignment.Fill
                                                            verticalAlignment: VerticalAlignment.Fill
                                                        }
                                                    }
                                                    ImageView {
                                                        visible: !!ListItemData.online && !backend.bbmStyle
                                                        imageSource: "asset:///icons/circle.png"
                                                        filterColor: Color.create("#22C55E")
                                                        loadEffect: ImageViewLoadEffect.None
                                                        preferredWidth: ui.du(1.8 * (friendRow.ListItem.view ? friendRow.ListItem.view.scaleZ : 1.0))
                                                        preferredHeight: ui.du(1.8 * (friendRow.ListItem.view ? friendRow.ListItem.view.scaleZ : 1.0))
                                                        horizontalAlignment: HorizontalAlignment.Right
                                                        verticalAlignment: VerticalAlignment.Bottom
                                                    }
                                                }
                                                Container {
                                                    layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                                                    verticalAlignment: VerticalAlignment.Center
                                                    layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                                                    Label {
                                                        text: ListItemData.name || ""
                                                        textFormat: TextFormat.Plain
                                                        topMargin: 0; bottomMargin: 0
                                                        textStyle {
                                                            fontSize: FontSize.Medium
                                                            fontWeight: FontWeight.Bold
                                                            color: Color.create(backend.primaryText)
                                                        }
                                                    }
                                                    Label {
                                                        visible: !!(ListItemData.online || (ListItemData.subtitle && ListItemData.subtitle.length > 0))
                                                        text: ListItemData.online ? backend.i18n.activeNow : (ListItemData.subtitle || "")
                                                        textFormat: TextFormat.Plain
                                                        topMargin: ui.du(0.15); bottomMargin: 0
                                                        textStyle {
                                                            fontSize: FontSize.XSmall
                                                            color: Color.create(ListItemData.online ? "#22C55E" : backend.secondaryText)
                                                        }
                                                    }
                                                }
                                            }
                                            Container {
                                                horizontalAlignment: HorizontalAlignment.Fill
                                                leftPadding: ui.du(9.2 * (friendRow.ListItem.view ? friendRow.ListItem.view.scaleZ : 1.0))
                                                Container {
                                                    horizontalAlignment: HorizontalAlignment.Fill
                                                    preferredHeight: ui.px(1)
                                                    background: Color.create(backend.dividerColor)
                                                }
                                            }
                                        }
                                    }
                                }
                            ]
                        }
                    }
                }

                // Stories live view (on-demand sync from Facebook Comet SSR)
                Container {
                    visible: peopleMainSeg.selectedValue === 1
                    layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                    horizontalAlignment: HorizontalAlignment.Fill
                    layout: StackLayout { orientation: LayoutOrientation.TopToBottom }

                    // Subtle inline indicator only while manually refreshing an existing tray
                    Container {
                        visible: backend.storiesLoading && backend.storiesCount > 0
                        horizontalAlignment: HorizontalAlignment.Fill
                        leftPadding: ui.du(1.8)
                        rightPadding: ui.du(1.8)
                        bottomPadding: ui.du(0.6)
                        Label {
                            text: backend.i18n.loadingStories
                            textStyle {
                                fontSize: FontSize.XXSmall
                                color: Color.create(backend.secondaryText)
                            }
                        }
                    }

                    Container {
                        layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                        horizontalAlignment: HorizontalAlignment.Fill
                        layout: DockLayout {}

                        // Loading state
                        Container {
                            visible: backend.storiesLoading && backend.storiesCount === 0
                            horizontalAlignment: HorizontalAlignment.Center
                            verticalAlignment: VerticalAlignment.Center
                            layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                            ActivityIndicator {
                                running: backend.storiesLoading && backend.storiesCount === 0
                                preferredWidth: ui.du(8)
                                preferredHeight: ui.du(8)
                                horizontalAlignment: HorizontalAlignment.Center
                            }
                            Label {
                                topMargin: ui.du(1.0)
                                text: backend.i18n.loadingStories
                                horizontalAlignment: HorizontalAlignment.Center
                                textStyle {
                                    fontSize: FontSize.Small
                                    color: Color.create(backend.secondaryText)
                                }
                            }
                        }

                        // Empty / Error state
                        Container {
                            visible: !backend.storiesLoading && backend.storiesCount === 0
                            horizontalAlignment: HorizontalAlignment.Center
                            verticalAlignment: VerticalAlignment.Center
                            leftPadding: ui.du(3.0)
                            rightPadding: ui.du(3.0)
                            layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                            ImageView {
                                imageSource: "asset:///icons/ic_camera.png"
                                filterColor: Color.create(backend.secondaryText)
                                loadEffect: ImageViewLoadEffect.None
                                scalingMethod: ScalingMethod.AspectFit
                                preferredWidth: ui.du(8)
                                preferredHeight: ui.du(8)
                                horizontalAlignment: HorizontalAlignment.Center
                                bottomMargin: ui.du(1.2)
                            }
                            Label {
                                text: backend.storiesError.length > 0 ? backend.storiesError : backend.i18n.noStories
                                multiline: true
                                horizontalAlignment: HorizontalAlignment.Center
                                textStyle {
                                    fontSize: FontSize.Small
                                    color: Color.create(backend.secondaryText)
                                    textAlign: TextAlign.Center
                                }
                            }
                            Button {
                                topMargin: ui.du(1.4)
                                text: backend.i18n.refresh
                                horizontalAlignment: HorizontalAlignment.Center
                                onClicked: {
                                    backend.loadStories(true);
                                }
                            }
                        }

                        // Stories tray grid (3 tiles/row on Passport, 2 tiles/row on other BB10 devices)
                        Container {
                            visible: backend.storiesCount > 0
                            horizontalAlignment: HorizontalAlignment.Fill
                            verticalAlignment: VerticalAlignment.Fill
                            leftPadding: ui.du(1.2)
                            rightPadding: ui.du(1.2)
                            bottomPadding: ui.du(1.0)
                            layout: DockLayout {}

                            ListView {
                                id: storiesList
                                scrollRole: ScrollRole.Main
                                horizontalAlignment: HorizontalAlignment.Fill
                                verticalAlignment: VerticalAlignment.Fill
                                dataModel: backend.storiesModel
                                layout: GridListLayout {
                                    columnCount: backend.isPassport ? 3 : 2
                                    cellAspectRatio: 0.64
                                    horizontalCellSpacing: ui.du(1.0)
                                    verticalCellSpacing: ui.du(1.0)
                                }

                                function openStoryAt(idx) {
                                    var total = dataModel.size();
                                    if (total <= 0 || idx < 0 || idx >= total) {
                                        return;
                                    }
                                    var all = [];
                                    for (var i = 0; i < total; ++i) {
                                        var row = dataModel.data([i]);
                                        if (row && row.id) {
                                            all.push({
                                                id: row.id,
                                                owner_id: row.owner_id || "",
                                                owner_name: row.owner_name || "",
                                                avatar_url: row.avatar_url || ""
                                            });
                                        }
                                    }
                                    if (all.length > 0) {
                                        rootPage.openStoryViewer(all, Math.min(idx, all.length - 1));
                                    }
                                }

                                onTriggered: {
                                    if (indexPath && indexPath.length > 0) {
                                        storiesList.openStoryAt(indexPath[0]);
                                    }
                                }

                                listItemComponents: [
                                    ListItemComponent {
                                        type: ""
                                        Container {
                                            id: storyTileRoot
                                            horizontalAlignment: HorizontalAlignment.Fill
                                            verticalAlignment: VerticalAlignment.Fill
                                            clipContentToBounds: true
                                            background: Color.create((ListItemData.bg_color && ListItemData.bg_color.length > 0) ? ListItemData.bg_color : (ListItemData.avatar_bg || "#1F2937"))
                                            layout: DockLayout {}

                                            // Full-bleed story preview photo (or avatar fallback while hydrating)
                                            ImageView {
                                                visible: (!!ListItemData.preview_url && ListItemData.preview_url.length > 0)
                                                    || ((!ListItemData.preview_text || ListItemData.preview_text.length === 0) && !!ListItemData.avatar_url && ListItemData.avatar_url.length > 0)
                                                imageSource: (ListItemData.preview_url && ListItemData.preview_url.length > 0)
                                                    ? ListItemData.preview_url
                                                    : (ListItemData.avatar_url || "")
                                                loadEffect: ImageViewLoadEffect.None
                                                scalingMethod: ScalingMethod.AspectFill
                                                horizontalAlignment: HorizontalAlignment.Fill
                                                verticalAlignment: VerticalAlignment.Fill
                                            }

                                            // Text/Note story preview snippet on colored background
                                            Container {
                                                visible: (!ListItemData.preview_url || ListItemData.preview_url.length === 0)
                                                    && !!ListItemData.preview_text && ListItemData.preview_text.length > 0
                                                horizontalAlignment: HorizontalAlignment.Fill
                                                verticalAlignment: VerticalAlignment.Center
                                                leftPadding: ui.du(1.0)
                                                rightPadding: ui.du(1.0)
                                                Label {
                                                    text: ListItemData.preview_text || ""
                                                    multiline: true
                                                    horizontalAlignment: HorizontalAlignment.Center
                                                    textStyle {
                                                        fontSize: FontSize.Small
                                                        fontWeight: FontWeight.Bold
                                                        color: Color.White
                                                        textAlign: TextAlign.Center
                                                    }
                                                }
                                            }

                                            // Fallback initials when neither preview, text, nor avatar exists
                                            Label {
                                                visible: (!ListItemData.preview_url || ListItemData.preview_url.length === 0)
                                                    && (!ListItemData.preview_text || ListItemData.preview_text.length === 0)
                                                    && (!ListItemData.avatar_url || ListItemData.avatar_url.length === 0)
                                                text: ListItemData.initials || "S"
                                                horizontalAlignment: HorizontalAlignment.Center
                                                verticalAlignment: VerticalAlignment.Center
                                                textStyle {
                                                    fontSize: FontSize.XXLarge
                                                    fontWeight: FontWeight.Bold
                                                    color: Color.White
                                                }
                                            }

                                            // Subtle dark scrim only while falling back to avatar
                                            Container {
                                                visible: (!ListItemData.preview_url || ListItemData.preview_url.length === 0)
                                                    && (!ListItemData.preview_text || ListItemData.preview_text.length === 0)
                                                horizontalAlignment: HorizontalAlignment.Fill
                                                verticalAlignment: VerticalAlignment.Fill
                                                background: Color.create("#44000000")
                                            }

                                            // Top-left avatar badge with unseen blue ring
                                            Container {
                                                horizontalAlignment: HorizontalAlignment.Left
                                                verticalAlignment: VerticalAlignment.Top
                                                leftMargin: ui.du(0.9)
                                                topMargin: ui.du(0.9)
                                                preferredWidth: ui.du(4.8)
                                                preferredHeight: ui.du(4.8)
                                                background: Color.create(ListItemData.has_unseen ? "#0084FF" : "#A1A1AA")
                                                leftPadding: ui.du(0.28)
                                                rightPadding: ui.du(0.28)
                                                topPadding: ui.du(0.28)
                                                bottomPadding: ui.du(0.28)
                                                layout: DockLayout {}
                                                Container {
                                                    horizontalAlignment: HorizontalAlignment.Fill
                                                    verticalAlignment: VerticalAlignment.Fill
                                                    background: Color.create(ListItemData.avatar_bg || "#0084FF")
                                                    clipContentToBounds: true
                                                    layout: DockLayout {}
                                                    Label {
                                                        visible: !ListItemData.avatar_url || ListItemData.avatar_url.length === 0
                                                        text: ListItemData.initials || "S"
                                                        horizontalAlignment: HorizontalAlignment.Center
                                                        verticalAlignment: VerticalAlignment.Center
                                                        textStyle {
                                                            fontSize: FontSize.XXSmall
                                                            fontWeight: FontWeight.Bold
                                                            color: Color.White
                                                        }
                                                    }
                                                    ImageView {
                                                        visible: !!ListItemData.avatar_url && ListItemData.avatar_url.length > 0
                                                        imageSource: ListItemData.avatar_url || ""
                                                        loadEffect: ImageViewLoadEffect.None
                                                        scalingMethod: ScalingMethod.AspectFill
                                                        horizontalAlignment: HorizontalAlignment.Fill
                                                        verticalAlignment: VerticalAlignment.Fill
                                                    }
                                                }
                                            }

                                            // Top-right card count pill when bucket has multiple slides
                                            Container {
                                                visible: ListItemData.card_count > 1
                                                horizontalAlignment: HorizontalAlignment.Right
                                                verticalAlignment: VerticalAlignment.Top
                                                rightMargin: ui.du(0.8)
                                                topMargin: ui.du(0.8)
                                                leftPadding: ui.du(0.75)
                                                rightPadding: ui.du(0.75)
                                                topPadding: ui.du(0.25)
                                                bottomPadding: ui.du(0.25)
                                                background: Color.create("#AA000000")
                                                Label {
                                                    text: "" + ListItemData.card_count
                                                    textStyle {
                                                        fontSize: FontSize.XXSmall
                                                        fontWeight: FontWeight.Bold
                                                        color: Color.White
                                                    }
                                                }
                                            }

                                            // Bottom scrim with owner name & timestamp
                                            Container {
                                                horizontalAlignment: HorizontalAlignment.Fill
                                                verticalAlignment: VerticalAlignment.Bottom
                                                background: Color.create("#B8000000")
                                                leftPadding: ui.du(0.9)
                                                rightPadding: ui.du(0.9)
                                                topPadding: ui.du(0.7)
                                                bottomPadding: ui.du(0.75)
                                                layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                                                Label {
                                                    text: ListItemData.owner_name || ""
                                                    multiline: true
                                                    textStyle {
                                                        fontSize: FontSize.XSmall
                                                        fontWeight: FontWeight.Bold
                                                        color: Color.White
                                                    }
                                                }
                                                Label {
                                                    visible: !!ListItemData.time_text && ListItemData.time_text.length > 0
                                                    topMargin: ui.du(0.15)
                                                    text: ListItemData.time_text || ""
                                                    textStyle {
                                                        fontSize: FontSize.XXSmall
                                                        color: Color.create("#D4D4D8")
                                                    }
                                                }
                                            }
                                        }
                                    }
                                ]
                            }
                        }
                    }
                }
            }
        }
    }

    Tab {
        id: archivedTab
        enabled: backend.loggedIn
        title: backend.i18n.archivedChats
        imageSource: "asset:///icons/ic_archive.png"

        Page {
            titleBar: TitleBar {
                title: backend.i18n.archivedChats
            }
            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                verticalAlignment: VerticalAlignment.Fill
                background: Color.create(backend.pageBg)
                layout: DockLayout {}
                Label {
                    visible: backend.archivedCount === 0
                    text: backend.i18n.noArchivedChats
                    multiline: true
                    horizontalAlignment: HorizontalAlignment.Center
                    verticalAlignment: VerticalAlignment.Center
                    textStyle {
                        fontSize: FontSize.Medium
                        color: Color.create(backend.secondaryText)
                        textAlign: TextAlign.Center
                    }
                }
                ListView {
                    visible: backend.archivedCount > 0
                    scrollRole: ScrollRole.Main
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                    dataModel: backend.threadsModel
                    onTriggered: {
                        var item = backend.threadsModel.data(indexPath);
                        if (item && item.id) {
                            mainTabs.activeTab = chatsTab;
                            rootPage.openThreadFromNotification(item.id);
                        }
                    }
                    listItemComponents: [
                        ListItemComponent {
                            type: ""
                            Container {
                                horizontalAlignment: HorizontalAlignment.Fill
                                leftPadding: ui.du(1.8)
                                rightPadding: ui.du(1.8)
                                topPadding: ui.du(1.2)
                                bottomPadding: ui.du(1.2)
                                layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                                Label {
                                    text: ListItemData.name || ""
                                    multiline: true
                                    textStyle {
                                        fontSize: FontSize.PercentageValue
                                        fontSizeValue: backend.menuFontPercent
                                        fontWeight: ListItemData.unread ? FontWeight.Bold : FontWeight.Normal
                                        color: Color.create(backend.primaryText)
                                    }
                                }
                                Label {
                                    visible: ListItemData.snippet && ListItemData.snippet.length > 0
                                    text: ListItemData.snippet || ""
                                    multiline: false
                                    textStyle {
                                        fontSize: FontSize.PercentageValue
                                        fontSizeValue: backend.menuFontPercent * 0.85
                                        color: Color.create(backend.secondaryText)
                                    }
                                }
                            }
                        }
                    ]
                }
            }
        }
    }

    Tab {
        id: callsTab
        enabled: backend.loggedIn
        title: backend.i18n.callsHistory
        imageSource: "asset:///icons/ic_call.png"

        Page {
            titleBar: TitleBar {
                title: backend.i18n.callsHistory
                acceptAction: ActionItem {
                    title: backend.i18n.refresh
                    onTriggered: {
                        backend.fetchCallHistory();
                    }
                }
            }
            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                verticalAlignment: VerticalAlignment.Fill
                background: Color.create(backend.pageBg)
                layout: DockLayout {}
                Label {
                    visible: !backend.callHistory || backend.callHistory.length === 0
                    text: backend.i18n.noCallsYet
                    multiline: true
                    horizontalAlignment: HorizontalAlignment.Center
                    verticalAlignment: VerticalAlignment.Center
                    textStyle {
                        fontSize: FontSize.Medium
                        color: Color.create(backend.secondaryText)
                        textAlign: TextAlign.Center
                    }
                }
                ListView {
                    scrollRole: ScrollRole.Main
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                    dataModel: callsTabModel
                    onTriggered: {
                        var item = callsTabModel.data(indexPath);
                        if (item && item.thread_id) {
                            backend.startCallToThread(item.thread_id, item.thread_name || "", !!item.encrypted, item.call_type || "voice");
                        }
                    }
                    listItemComponents: [
                        ListItemComponent {
                            type: ""
                            Container {
                                horizontalAlignment: HorizontalAlignment.Fill
                                leftPadding: ui.du(1.8)
                                rightPadding: ui.du(1.8)
                                topPadding: ui.du(1.2)
                                bottomPadding: ui.du(1.2)
                                layout: StackLayout { orientation: LayoutOrientation.LeftToRight }
                                Container {
                                    preferredWidth: ui.du(5.4)
                                    preferredHeight: ui.du(5.4)
                                    minWidth: ui.du(5.4)
                                    minHeight: ui.du(5.4)
                                    rightMargin: ui.du(1.4)
                                    verticalAlignment: VerticalAlignment.Center
                                    layout: DockLayout {}
                                    ImageView {
                                        imageSource: "asset:///icons/circle.png"
                                        filterColor: Color.create(backend.surfaceBg)
                                        loadEffect: ImageViewLoadEffect.None
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        verticalAlignment: VerticalAlignment.Fill
                                    }
                                    ImageView {
                                        imageSource: ListItemData.is_self
                                            ? (ListItemData.call_missed ? "asset:///icons/ic_call_out_missed.png" : "asset:///icons/ic_call_out.png")
                                            : (ListItemData.call_missed ? "asset:///icons/ic_call_in_missed.png" : "asset:///icons/ic_call_in.png")
                                        filterColor: Color.create(ListItemData.is_self
                                            ? (ListItemData.call_missed ? "#F59E0B" : "#22C55E")
                                            : (ListItemData.call_missed ? "#EF4444" : "#0084FF"))
                                        loadEffect: ImageViewLoadEffect.None
                                        scalingMethod: ScalingMethod.AspectFit
                                        preferredWidth: ui.du(3.6)
                                        preferredHeight: ui.du(3.6)
                                        horizontalAlignment: HorizontalAlignment.Center
                                        verticalAlignment: VerticalAlignment.Center
                                    }
                                }
                                Container {
                                    layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                                    verticalAlignment: VerticalAlignment.Center
                                    layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                                    Label {
                                        text: ListItemData.thread_name || ""
                                        textFormat: TextFormat.Plain
                                        topMargin: 0
                                        bottomMargin: 0
                                        textStyle {
                                            fontSize: FontSize.Medium
                                            fontWeight: FontWeight.Bold
                                            color: Color.create(ListItemData.call_missed ? "#EF4444" : backend.primaryText)
                                        }
                                    }
                                    Label {
                                        text: (ListItemData.text || ((ListItemData.call_type === "video") ? "Video" : "Voice")) + (ListItemData.timeLabel ? (" \u00B7 " + ListItemData.timeLabel) : "")
                                        textFormat: TextFormat.Plain
                                        topMargin: 0
                                        bottomMargin: 0
                                        textStyle {
                                            fontSize: FontSize.XSmall
                                            color: Color.create(ListItemData.call_missed ? "#EF4444" : backend.secondaryText)
                                        }
                                    }
                                }
                                ImageView {
                                    imageSource: ListItemData.call_type === "video" ? "asset:///icons/ic_video_call.png" : "asset:///icons/ic_call.png"
                                    filterColor: Color.create(backend.secondaryText)
                                    loadEffect: ImageViewLoadEffect.None
                                    scalingMethod: ScalingMethod.AspectFit
                                    preferredWidth: ui.du(3.6)
                                    preferredHeight: ui.du(3.6)
                                    leftMargin: ui.du(1.0)
                                    verticalAlignment: VerticalAlignment.Center
                                }
                            }
                        }
                    ]
                }
            }
        }
    }

    attachedObjects: [
        ArrayDataModel {
            id: onlineModel
        },
        ArrayDataModel {
            id: callsTabModel
        },
        SystemToast {
            id: toast
        },
        SystemDialog {
            id: logoutDialog
            title: backend.i18n.logoutTitle
            body: backend.i18n.logoutBody
            confirmButton.label: backend.i18n.logoutTitle
            cancelButton.label: backend.i18n.cancel
            onFinished: {
                if (result == SystemUiResult.ConfirmButtonSelection) {
                    backend.logout();
                }
            }
        },
        SystemDialog {
            id: deleteChatDialog
            title: backend.i18n.deleteChat
            body: backend.i18n.deleteChatConfirm
            confirmButton.label: backend.i18n.deleteLabel
            cancelButton.label: backend.i18n.cancel
            onFinished: {
                if (result == SystemUiResult.ConfirmButtonSelection && rootPage.pendingDeleteThreadId.length > 0) {
                    backend.deleteThread(rootPage.pendingDeleteThreadId);
                    rootPage.pendingDeleteThreadId = "";
                }
            }
        },
        ComponentDefinition {
            id: coverDef
            source: "AppCover.qml"
        },
        ComponentDefinition {
            id: callSheetDef
            source: "CallSheet.qml"
        },
        ComponentDefinition {
            id: loginSheetDef
            source: "LoginSheet.qml"
        },
        ComponentDefinition {
            id: chatPageDef
            source: "ChatPage.qml"
        },
        ComponentDefinition {
            id: communityPageDef
            source: "CommunityPage.qml"
        },
        ComponentDefinition {
            id: metaAiPageDef
            source: "MetaAIPage.qml"
        },
        ComponentDefinition {
            id: logSheetDef
            source: "LogSheet.qml"
        },
        ComponentDefinition {
            id: pinSheetDef
            source: "PinSheet.qml"
        },
        ComponentDefinition {
            id: settingsSheetDef
            source: "SettingsSheet.qml"
        },
        ComponentDefinition {
            id: aboutSheetDef
            source: "AboutSheet.qml"
        },
        ComponentDefinition {
            id: imageViewerDef
            source: "ImageViewerSheet.qml"
        },
        TextStyleDefinition {
            id: emojiFontDef
            fontFamily: "MessengerEmoji, sans-serif"
            rules: FontFaceRule {
                source: "asset:///fonts/MessengerEmoji.ttf"
                fontFamily: "MessengerEmoji"
            }
        },
        TextStyleDefinition {
            id: bbmEmojiFontDef
            fontFamily: "MessengerEmoji, Slate Pro, sans-serif"
            rules: FontFaceRule {
                source: "asset:///fonts/MessengerEmoji.ttf"
                fontFamily: "MessengerEmoji"
            }
        },
        ComponentDefinition {
            id: newChatSheetDef
            source: "NewChatSheet.qml"
        },
        ComponentDefinition {
            id: storyViewerDef
            source: "StoryViewerSheet.qml"
        },
        Sheet {
            id: appLockSheet
            peekEnabled: false
            onClosed: {
                rootPage.syncCallSheet();
            }
            Page {
                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                    background: Color.create(backend.pageBg)
                    leftPadding: ui.du(4.0)
                    rightPadding: ui.du(4.0)
                    layout: DockLayout {
                    }
                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        verticalAlignment: VerticalAlignment.Center
                        layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                        ImageView {
                            imageSource: "asset:///icons/ic_lock.png"
                            filterColor: Color.create(backend.primaryText)
                            loadEffect: ImageViewLoadEffect.None
                            preferredWidth: ui.du(9)
                            preferredHeight: ui.du(9)
                            horizontalAlignment: HorizontalAlignment.Center
                            bottomMargin: ui.du(1.4)
                        }
                        Label {
                            text: backend.i18n.appLock
                            horizontalAlignment: HorizontalAlignment.Center
                            textStyle {
                                fontSize: FontSize.Large
                                fontWeight: FontWeight.Bold
                                color: Color.create(backend.primaryText)
                            }
                        }
                        PinOtpInput {
                            id: appLockOtp
                            topMargin: ui.du(2.0)
                            onSubmitted: {
                                if (!backend.unlockApp(pin)) {
                                    appLockErrLabel.text = backend.i18n.wrongPin;
                                    appLockOtp.clear();
                                    appLockOtp.focusInput();
                                }
                            }
                        }
                        Label {
                            id: appLockErrLabel
                            text: ""
                            topMargin: ui.du(0.8)
                            horizontalAlignment: HorizontalAlignment.Center
                            textStyle {
                                fontSize: FontSize.Small
                                color: Color.create("#EF4444")
                            }
                        }
                        Button {
                            topMargin: ui.du(1.4)
                            horizontalAlignment: HorizontalAlignment.Fill
                            appearance: ControlAppearance.Primary
                            text: backend.i18n.unlockApp
                            enabled: appLockOtp.value.length == 6
                            onClicked: {
                                if (!backend.unlockApp(appLockOtp.value)) {
                                    appLockErrLabel.text = backend.i18n.wrongPin;
                                    appLockOtp.clear();
                                    appLockOtp.focusInput();
                                }
                            }
                        }
                    }
                }
            }
        }
    ]
}
