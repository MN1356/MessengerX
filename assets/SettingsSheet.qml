import bb.cascades 1.4

Sheet {
    id: settingsSheet
    property bool ready: false

    signal openLoginRequested()
    signal openPinRequested()
    signal openLogsRequested()
    signal logoutRequested()

    onCreationCompleted: {
        ready = true;
    }

    function openCategory(def) {
        var p = def.createObject();
        if (!p) {
            return;
        }
        p.sheet = settingsSheet;
        settingsNav.push(p);
    }

    onClosed: {
        settingsSheet.destroy();
    }

    NavigationPane {
        id: settingsNav

        onPopTransitionEnded: {
            if (page && page != mainSettingsPage) {
                if (page.cleanup) {
                    page.cleanup();
                }
                page.destroy();
            }
        }

        Page {
            id: mainSettingsPage

            titleBar: TitleBar {
                title: backend.i18n.settingsTitle
                dismissAction: ActionItem {
                    title: backend.i18n.close
                    onTriggered: {
                        settingsSheet.close();
                    }
                }
            }

            ScrollView {
                scrollRole: ScrollRole.Main
                scrollViewProperties.scrollMode: ScrollMode.Vertical
                horizontalAlignment: HorizontalAlignment.Fill
                verticalAlignment: VerticalAlignment.Fill

                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    background: Color.create(backend.pageBg)
                    bottomPadding: ui.du(2.4)

                    // Left-aligned BB10 Profile Masthead (matches ThreadInfoSheet)
                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        leftPadding: ui.du(2.4)
                        rightPadding: ui.du(2.4)
                        topPadding: ui.du(2.0)
                        bottomPadding: ui.du(1.6)
                        layout: StackLayout {
                            orientation: LayoutOrientation.LeftToRight
                        }
                        gestureHandlers: [
                            TapHandler {
                                onTapped: {
                                    settingsSheet.openCategory(accountPageDef);
                                }
                            }
                        ]

                        // Avatar
                        Container {
                            verticalAlignment: VerticalAlignment.Center
                            preferredWidth: ui.du(9.6)
                            preferredHeight: ui.du(9.6)
                            layout: DockLayout {
                            }

                            Container {
                                visible: !backend.loggedIn || backend.userAvatarUrl.length == 0
                                horizontalAlignment: HorizontalAlignment.Fill
                                verticalAlignment: VerticalAlignment.Fill
                                layout: DockLayout {
                                }
                                ImageView {
                                    imageSource: "asset:///icons/circle.png"
                                    filterColor: Color.create(backend.loggedIn ? "#0084FF" : "#6B7280")
                                    loadEffect: ImageViewLoadEffect.None
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    verticalAlignment: VerticalAlignment.Fill
                                }
                                Label {
                                    horizontalAlignment: HorizontalAlignment.Center
                                    verticalAlignment: VerticalAlignment.Center
                                    topMargin: 0
                                    bottomMargin: 0
                                    text: backend.loggedIn ? backend.userInitials : "?"
                                    textStyle {
                                        fontSize: FontSize.XLarge
                                        fontWeight: FontWeight.Bold
                                        color: Color.White
                                    }
                                }
                            }

                            ImageView {
                                visible: backend.loggedIn && backend.userAvatarUrl.length > 0
                                imageSource: backend.userAvatarUrl
                                loadEffect: ImageViewLoadEffect.None
                                scalingMethod: ScalingMethod.AspectFit
                                horizontalAlignment: HorizontalAlignment.Fill
                                verticalAlignment: VerticalAlignment.Fill
                            }

                            ImageView {
                                visible: backend.lightMode && backend.loggedIn && backend.userAvatarUrl.length > 0
                                imageSource: "asset:///icons/avatar_ring.png"
                                filterColor: Color.create("#D1D5DB")
                                loadEffect: ImageViewLoadEffect.None
                                horizontalAlignment: HorizontalAlignment.Fill
                                verticalAlignment: VerticalAlignment.Fill
                            }

                            Container {
                                visible: backend.loggedIn && backend.connected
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

                        // Name + Username/ID + Connection Status
                        Container {
                            layoutProperties: StackLayoutProperties {
                                spaceQuota: 1
                            }
                            leftPadding: ui.du(1.8)
                            verticalAlignment: VerticalAlignment.Center
                            layout: StackLayout {
                                orientation: LayoutOrientation.TopToBottom
                            }

                            Label {
                                horizontalAlignment: HorizontalAlignment.Left
                                topMargin: 0
                                bottomMargin: 0
                                multiline: true
                                textFormat: TextFormat.Plain
                                text: backend.loggedIn && backend.userName.length > 0 ? backend.userName : backend.i18n.notSignedIn
                                textStyle {
                                    base: SystemDefaults.TextStyles.BigText
                                    fontWeight: FontWeight.Bold
                                    color: Color.create(backend.primaryText)
                                }
                            }

                            Label {
                                visible: backend.loggedIn
                                horizontalAlignment: HorizontalAlignment.Left
                                topMargin: ui.du(0.2)
                                bottomMargin: 0
                                textFormat: TextFormat.Plain
                                text: backend.userUsername.length > 0 ? ("@" + backend.userUsername) : ("ID: " + backend.userId)
                                textStyle {
                                    base: SystemDefaults.TextStyles.SubtitleText
                                    color: Color.create(backend.secondaryText)
                                }
                            }

                            Label {
                                horizontalAlignment: HorizontalAlignment.Left
                                topMargin: ui.du(0.2)
                                bottomMargin: 0
                                multiline: true
                                textFormat: TextFormat.Plain
                                text: backend.loggedIn
                                    ? (backend.connected
                                        ? (backend.e2eeConnected ? backend.i18n.e2eeConnected : backend.statusText)
                                        : backend.statusText)
                                    : backend.i18n.signInOrCookies
                                textStyle {
                                    base: SystemDefaults.TextStyles.SmallText
                                    color: Color.create(backend.secondaryText)
                                }
                            }
                        }
                    }

                    // Section: Preferences
                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        leftPadding: ui.du(2.4)
                        rightPadding: ui.du(2.4)
                        topPadding: ui.du(2.0)
                        layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                        Label {
                            text: backend.i18n.secGeneral.toUpperCase()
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

                        // Inline Toggle: Light Mode
                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            leftPadding: ui.du(2.4)
                            rightPadding: ui.du(2.4)
                            topPadding: ui.du(1.4)
                            bottomPadding: ui.du(1.4)
                            layout: StackLayout { orientation: LayoutOrientation.LeftToRight }

                            ImageView {
                                imageSource: "asset:///icons/ic_theme.png"
                                filterColor: Color.create(backend.lightMode ? "#111827" : "#F3F4F6")
                                loadEffect: ImageViewLoadEffect.None
                                scalingMethod: ScalingMethod.AspectFit
                                preferredWidth: ui.du(5.2)
                                preferredHeight: ui.du(5.2)
                                rightMargin: ui.du(1.8)
                                verticalAlignment: VerticalAlignment.Center
                            }

                            Container {
                                layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                                verticalAlignment: VerticalAlignment.Center
                                rightPadding: ui.du(1.2)
                                layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                                Label {
                                    text: backend.i18n.lightMode
                                    topMargin: 0
                                    bottomMargin: 0
                                    textStyle {
                                        fontSize: FontSize.Medium
                                        fontWeight: FontWeight.Normal
                                        color: Color.create(backend.primaryText)
                                    }
                                }
                                Label {
                                    text: backend.i18n.lightModeDesc
                                    multiline: true
                                    topMargin: ui.du(0.15)
                                    bottomMargin: 0
                                    textStyle {
                                        fontSize: FontSize.XSmall
                                        color: Color.create(backend.secondaryText)
                                    }
                                }
                            }

                            ToggleButton {
                                verticalAlignment: VerticalAlignment.Center
                                checked: backend.lightMode
                                onCheckedChanged: {
                                    if (settingsSheet.ready && checked != backend.lightMode) {
                                        backend.setLightMode(checked);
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
                                background: Color.create(backend.dividerColor)
                            }
                        }

                        // Inline Toggle: Active Status
                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            leftPadding: ui.du(2.4)
                            rightPadding: ui.du(2.4)
                            topPadding: ui.du(1.4)
                            bottomPadding: ui.du(1.4)
                            layout: StackLayout { orientation: LayoutOrientation.LeftToRight }

                            ImageView {
                                imageSource: "asset:///icons/ic_account.png"
                                filterColor: Color.create(backend.lightMode ? "#111827" : "#F3F4F6")
                                loadEffect: ImageViewLoadEffect.None
                                scalingMethod: ScalingMethod.AspectFit
                                preferredWidth: ui.du(5.2)
                                preferredHeight: ui.du(5.2)
                                rightMargin: ui.du(1.8)
                                verticalAlignment: VerticalAlignment.Center
                            }

                            Container {
                                layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                                verticalAlignment: VerticalAlignment.Center
                                rightPadding: ui.du(1.2)
                                layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                                Label {
                                    text: backend.i18n.activeStatus
                                    topMargin: 0
                                    bottomMargin: 0
                                    textStyle {
                                        fontSize: FontSize.Medium
                                        fontWeight: FontWeight.Normal
                                        color: Color.create(backend.primaryText)
                                    }
                                }
                                Label {
                                    text: backend.i18n.activeStatusDesc
                                    multiline: true
                                    topMargin: ui.du(0.15)
                                    bottomMargin: 0
                                    textStyle {
                                        fontSize: FontSize.XSmall
                                        color: Color.create(backend.secondaryText)
                                    }
                                }
                            }

                            ToggleButton {
                                verticalAlignment: VerticalAlignment.Center
                                checked: backend.activeStatusVisible
                                onCheckedChanged: {
                                    if (settingsSheet.ready && checked != backend.activeStatusVisible) {
                                        backend.setActiveStatusVisible(checked);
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
                                background: Color.create(backend.dividerColor)
                            }
                        }

                        // Inline Toggle: BBM Mode
                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            leftPadding: ui.du(2.4)
                            rightPadding: ui.du(2.4)
                            topPadding: ui.du(1.4)
                            bottomPadding: ui.du(1.4)
                            layout: StackLayout { orientation: LayoutOrientation.LeftToRight }

                            ImageView {
                                imageSource: "asset:///icons/ic_call_chat.png"
                                filterColor: Color.create(backend.lightMode ? "#111827" : "#F3F4F6")
                                loadEffect: ImageViewLoadEffect.None
                                scalingMethod: ScalingMethod.AspectFit
                                preferredWidth: ui.du(5.2)
                                preferredHeight: ui.du(5.2)
                                rightMargin: ui.du(1.8)
                                verticalAlignment: VerticalAlignment.Center
                            }

                            Container {
                                layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                                verticalAlignment: VerticalAlignment.Center
                                rightPadding: ui.du(1.2)
                                layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                                Label {
                                    text: backend.i18n.bbmStyle
                                    topMargin: 0
                                    bottomMargin: 0
                                    textStyle {
                                        fontSize: FontSize.Medium
                                        fontWeight: FontWeight.Normal
                                        color: Color.create(backend.primaryText)
                                    }
                                }
                                Label {
                                    text: backend.i18n.bbmStyleDesc
                                    multiline: true
                                    topMargin: ui.du(0.15)
                                    bottomMargin: 0
                                    textStyle {
                                        fontSize: FontSize.XSmall
                                        color: Color.create(backend.secondaryText)
                                    }
                                }
                            }

                            ActivityIndicator {
                                visible: backend.bbmSwitching
                                running: backend.bbmSwitching
                                preferredWidth: ui.du(5.2)
                                preferredHeight: ui.du(5.2)
                                rightMargin: ui.du(1.0)
                                verticalAlignment: VerticalAlignment.Center
                            }

                            ToggleButton {
                                id: bbmModeToggle
                                property bool bbmSync: backend.bbmStyle
                                verticalAlignment: VerticalAlignment.Center
                                enabled: !backend.bbmSwitching
                                checked: backend.bbmStyle
                                onBbmSyncChanged: {
                                    if (bbmModeToggle.checked != bbmSync) {
                                        bbmModeToggle.checked = bbmSync;
                                    }
                                }
                                onCheckedChanged: {
                                    if (settingsSheet.ready && !backend.bbmSwitching && checked != backend.bbmStyle) {
                                        var target = checked;
                                        bbmModeToggle.checked = backend.bbmStyle;
                                        backend.requestBbmStyleSwitch(target);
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
                                background: Color.create(backend.dividerColor)
                            }
                        }

                        SettingsRow {
                            iconSource: "asset:///icons/ic_settings.png"
                            title: backend.i18n.secGeneral
                            description: (backend.fontSizeLevel == 0 ? backend.i18n.fontSmall
                                    : (backend.fontSizeLevel == 2 ? backend.i18n.fontMedium
                                    : (backend.fontSizeLevel == 3 ? backend.i18n.fontLarge
                                    : (backend.fontSizeLevel == 4 ? backend.i18n.fontXLarge : backend.i18n.fontNormal))))
                                + (backend.compactMode ? (" \u00B7 " + backend.i18n.compactMode) : "")
                            badgeText: backend.language.toUpperCase()
                            showChevron: true
                            showDivider: false
                            onClicked: {
                                settingsSheet.openCategory(generalPageDef);
                            }
                        }
                    }

                    // Section: Privacy & Account
                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        leftPadding: ui.du(2.4)
                        rightPadding: ui.du(2.4)
                        topPadding: ui.du(2.0)
                        layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                        Label {
                            text: backend.i18n.secAccountSecurity.toUpperCase()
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
                            iconSource: "asset:///icons/ic_lock.png"
                            title: backend.i18n.secAccountSecurity
                            description: backend.loggedIn
                                ? (backend.historyEnrolled ? ("E2EE \u00B7 " + backend.i18n.e2eeUnlocked) : (backend.e2eeConnected ? backend.i18n.e2eeConnected : backend.statusText))
                                : backend.i18n.notSignedIn
                            badgeText: (backend.savedAccounts && backend.savedAccounts.length > 1) ? ("" + backend.savedAccounts.length) : ""
                            showChevron: true
                            onClicked: {
                                settingsSheet.openCategory(accountPageDef);
                            }
                        }

                        // Inline Toggle: Read Receipts
                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            leftPadding: ui.du(2.4)
                            rightPadding: ui.du(2.4)
                            topPadding: ui.du(1.4)
                            bottomPadding: ui.du(1.4)
                            layout: StackLayout { orientation: LayoutOrientation.LeftToRight }

                            ImageView {
                                imageSource: "asset:///icons/ic_info.png"
                                filterColor: Color.create(backend.lightMode ? "#111827" : "#F3F4F6")
                                loadEffect: ImageViewLoadEffect.None
                                scalingMethod: ScalingMethod.AspectFit
                                preferredWidth: ui.du(5.2)
                                preferredHeight: ui.du(5.2)
                                rightMargin: ui.du(1.8)
                                verticalAlignment: VerticalAlignment.Center
                            }

                            Container {
                                layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                                verticalAlignment: VerticalAlignment.Center
                                rightPadding: ui.du(1.2)
                                layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                                Label {
                                    text: backend.i18n.readReceipts
                                    topMargin: 0
                                    bottomMargin: 0
                                    textStyle {
                                        fontSize: FontSize.Medium
                                        fontWeight: FontWeight.Normal
                                        color: Color.create(backend.primaryText)
                                    }
                                }
                                Label {
                                    text: backend.i18n.readReceiptsDesc
                                    multiline: true
                                    topMargin: ui.du(0.15)
                                    bottomMargin: 0
                                    textStyle {
                                        fontSize: FontSize.XSmall
                                        color: Color.create(backend.secondaryText)
                                    }
                                }
                            }

                            ToggleButton {
                                verticalAlignment: VerticalAlignment.Center
                                checked: backend.sendReadReceipts
                                onCheckedChanged: {
                                    if (settingsSheet.ready && checked != backend.sendReadReceipts) {
                                        backend.setSendReadReceipts(checked);
                                    }
                                }
                            }
                        }
                    }

                    // Section: System
                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        leftPadding: ui.du(2.4)
                        rightPadding: ui.du(2.4)
                        topPadding: ui.du(2.0)
                        layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                        Label {
                            text: backend.i18n.secSystem.toUpperCase()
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
                            iconSource: "asset:///icons/ic_logs.png"
                            title: backend.i18n.secSystem
                            description: (memoryPatch.installed ? "128MB" : "32MB") + " \u00B7 " + backend.i18n.logs + " \u00B7 " + backend.i18n.mediaCache
                            badgeText: "v" + backend.appVersion
                            showChevron: true
                            onClicked: {
                                settingsSheet.openCategory(systemPageDef);
                            }
                        }

                        SettingsRow {
                            visible: backend.loggedIn
                            iconSource: "asset:///icons/ic_logout.png"
                            title: backend.i18n.signOut
                            destructive: true
                            showDivider: false
                            onClicked: {
                                settingsSheet.close();
                                settingsSheet.logoutRequested();
                            }
                        }

                        SettingsRow {
                            visible: !backend.loggedIn
                            iconSource: "asset:///icons/ic_account.png"
                            title: backend.i18n.signIn
                            showDivider: false
                            onClicked: {
                                settingsSheet.close();
                                settingsSheet.openLoginRequested();
                            }
                        }
                    }

                    Label {
                        text: "MessengerX v" + backend.appVersion
                        horizontalAlignment: HorizontalAlignment.Center
                        topMargin: ui.du(2.2)
                        bottomMargin: ui.du(1.0)
                        textStyle {
                            fontSize: FontSize.XSmall
                            color: Color.create(backend.secondaryText)
                        }
                    }
                }
            }

            attachedObjects: [
                ComponentDefinition {
                    id: generalPageDef
                    source: "SettingsGeneralPage.qml"
                },
                ComponentDefinition {
                    id: accountPageDef
                    source: "SettingsAccountPage.qml"
                },
                ComponentDefinition {
                    id: systemPageDef
                    source: "SettingsSystemPage.qml"
                }
            ]
        }
    }
}
