import bb.cascades 1.4

Sheet {
    id: settingsSheet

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
        settingsSheet.destroy();
    }

    NavigationPane {
        id: settingsNav

        onPopTransitionEnded: {
            if (page && page != mainSettingsPage) {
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

                    // Account Profile Pane on Main Settings Page
                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        leftPadding: ui.du(2.2)
                        rightPadding: ui.du(2.2)
                        topPadding: ui.du(2.0)
                        bottomPadding: ui.du(1.8)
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

                        Container {
                            verticalAlignment: VerticalAlignment.Center
                            rightMargin: ui.du(1.6)
                            preferredWidth: ui.du(8.6)
                            preferredHeight: ui.du(8.6)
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
                                        fontSize: FontSize.Medium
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

                        Container {
                            layoutProperties: StackLayoutProperties {
                                spaceQuota: 1
                            }
                            verticalAlignment: VerticalAlignment.Center
                            layout: StackLayout {
                                orientation: LayoutOrientation.TopToBottom
                            }

                            Label {
                                text: backend.loggedIn && backend.userName.length > 0 ? backend.userName : backend.i18n.notSignedIn
                                textFormat: TextFormat.Plain
                                multiline: true
                                topMargin: 0
                                bottomMargin: 0
                                textStyle {
                                    base: SystemDefaults.TextStyles.TitleText
                                    fontWeight: FontWeight.Bold
                                    color: Color.create(backend.primaryText)
                                }
                            }

                            Label {
                                visible: backend.loggedIn && (backend.userEmail.length > 0 || backend.userId.length > 0)
                                text: backend.userEmail.length > 0 ? backend.userEmail : ("ID: " + backend.userId)
                                textFormat: TextFormat.Plain
                                multiline: true
                                topMargin: ui.du(0.2)
                                bottomMargin: 0
                                textStyle {
                                    base: SystemDefaults.TextStyles.SubtitleText
                                    color: Color.create(backend.secondaryText)
                                }
                            }

                            Label {
                                text: backend.loggedIn
                                    ? (backend.connected
                                        ? (backend.e2eeConnected
                                            ? (backend.historyEnrolled ? (backend.i18n.e2eeConnected + " \u00B7 " + backend.i18n.e2eeUnlocked) : backend.i18n.e2eeConnected)
                                            : backend.statusText)
                                        : backend.statusText)
                                    : backend.i18n.signInOrCookies
                                multiline: true
                                topMargin: ui.du(0.2)
                                bottomMargin: 0
                                textStyle {
                                    base: SystemDefaults.TextStyles.SmallText
                                    color: Color.create(backend.loggedIn && backend.connected ? "#22C55E" : backend.secondaryText)
                                }
                            }
                        }
                    }

                    Header {
                        title: backend.i18n.settingsTitle
                    }

                    StandardListItem {
                        imageSource: "asset:///icons/ic_theme.png"
                        title: backend.i18n.secGeneral
                        description: backend.language.toUpperCase()
                            + " \u00B7 "
                            + (backend.lightMode ? backend.i18n.lightMode : "Dark")
                            + " \u00B7 "
                            + (backend.fontSizeLevel == 0 ? backend.i18n.fontSmall
                                : (backend.fontSizeLevel == 2 ? backend.i18n.fontMedium
                                : (backend.fontSizeLevel == 3 ? backend.i18n.fontLarge
                                : (backend.fontSizeLevel == 4 ? backend.i18n.fontXLarge : backend.i18n.fontNormal))))
                        gestureHandlers: [
                            TapHandler {
                                onTapped: {
                                    settingsSheet.openCategory(generalPageDef);
                                }
                            }
                        ]
                    }

                    StandardListItem {
                        imageSource: "asset:///icons/ic_account.png"
                        title: backend.i18n.secAccountSecurity
                        description: backend.loggedIn
                            ? ((backend.userName.length > 0 ? backend.userName : ("ID: " + backend.userId))
                                + " \u00B7 "
                                + (backend.historyEnrolled ? backend.i18n.e2eeUnlocked : (backend.e2eeConnected ? backend.i18n.e2eeConnected : backend.statusText)))
                            : backend.i18n.notSignedIn
                        gestureHandlers: [
                            TapHandler {
                                onTapped: {
                                    settingsSheet.openCategory(accountPageDef);
                                }
                            }
                        ]
                    }

                    StandardListItem {
                        imageSource: "asset:///icons/ic_logs.png"
                        title: backend.i18n.secSystem
                        description: (memoryPatch.installed ? backend.i18n.headlessPatchInstalled : backend.i18n.headlessPatchTitle)
                            + " \u00B7 " + backend.i18n.diagnosticsLogs
                        gestureHandlers: [
                            TapHandler {
                                onTapped: {
                                    settingsSheet.openCategory(systemPageDef);
                                }
                            }
                        ]
                    }

                    Label {
                        text: "MessengerX v" + backend.appVersion
                        horizontalAlignment: HorizontalAlignment.Center
                        topMargin: ui.du(2.4)
                        bottomMargin: ui.du(2.0)
                        textStyle {
                            base: SystemDefaults.TextStyles.SmallText
                            color: Color.Gray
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