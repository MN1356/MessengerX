import bb.cascades 1.4

Sheet {
    id: settingsSheet
    property variant mainNavigation
    property variant emojiStyle: mainNavigation ? mainNavigation.emojiStyle : SystemDefaults.TextStyles.BodyText

    signal openLoginRequested()
    signal openPinRequested()
    signal openLogsRequested()
    signal logoutRequested()

    function openCategory(def) {
        var p = def.createObject();
        if (!p) {
            return;
        }
        p.sheet = settingsSheet;
        settingsNav.push(p);
    }

    onClosed: {
        for (var i = settingsNav.count() - 1; i > 0; --i) {
            var p = settingsNav.at(i);
            if (p && p.cleanup) {
                p.cleanup();
            }
        }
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

                    SettingsSectionDivider {}

                    SettingsRow {
                        iconSource: "asset:///icons/ic_settings.png"
                        title: backend.i18n.secGeneral
                        description: backend.i18n.generalCategoryDesc
                        showChevron: true
                        showDivider: false
                        onClicked: { settingsSheet.openCategory(generalPageDef); }
                    }

                    SettingsSectionDivider {}

                    SettingsRow {
                        iconSource: "asset:///icons/ic_lock.png"
                        title: backend.i18n.secAccountSecurity
                        description: backend.i18n.accountCategoryDesc
                        showChevron: true
                        showDivider: false
                        onClicked: { settingsSheet.openCategory(accountPageDef); }
                    }

                    SettingsSectionDivider {}

                    SettingsRow {
                        iconSource: "asset:///icons/ic_logs.png"
                        title: backend.i18n.secSystem
                        description: backend.i18n.systemCategoryDesc
                        showChevron: true
                        showDivider: false
                        onClicked: { settingsSheet.openCategory(systemPageDef); }
                    }

                    Label {
                        text: "MessengerX v" + backend.appVersion
                        horizontalAlignment: HorizontalAlignment.Center
                        topMargin: ui.du(2.2)
                        bottomMargin: ui.du(1.0)
                        textStyle {
                            fontSize: FontSize.PercentageValue
                            fontSizeValue: backend.menuFontPercent * 0.75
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
