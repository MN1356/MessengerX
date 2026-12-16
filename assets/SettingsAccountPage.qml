import bb.cascades 1.4

Page {
    id: accountPage
    property variant sheet
    property bool ready: false

    titleBar: TitleBar {
        title: backend.i18n.secAccountSecurity
    }

    onCreationCompleted: {
        ready = true;
        backend.savedAccountsChanged.connect(accountPage.syncAccounts);
        accountPage.syncAccounts();
    }

    function syncAccounts() {
        savedAccountsModel.clear();
        var list = backend.savedAccounts;
        if (list && list.length > 0) {
            savedAccountsModel.append(list);
        }
    }

    attachedObjects: [
        ArrayDataModel {
            id: savedAccountsModel
        }
    ]

    ScrollView {
        scrollRole: ScrollRole.Main
        scrollViewProperties.scrollMode: ScrollMode.Vertical
        horizontalAlignment: HorizontalAlignment.Fill
        verticalAlignment: VerticalAlignment.Fill

        Container {
            horizontalAlignment: HorizontalAlignment.Fill
            bottomPadding: ui.du(2.5)

            // Compact Account Summary Header
            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                leftPadding: ui.du(2.0)
                rightPadding: ui.du(2.0)
                topPadding: ui.du(1.8)
                bottomPadding: ui.du(1.6)
                layout: StackLayout {
                    orientation: LayoutOrientation.LeftToRight
                }

                Container {
                    verticalAlignment: VerticalAlignment.Center
                    rightMargin: ui.du(1.5)
                    preferredWidth: ui.du(7.8)
                    preferredHeight: ui.du(7.8)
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
                }

                Container {
                    layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                    verticalAlignment: VerticalAlignment.Center
                    layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                    Label {
                        text: backend.loggedIn && backend.userName.length > 0 ? backend.userName : backend.i18n.notSignedIn
                        textFormat: TextFormat.Plain
                        topMargin: 0
                        bottomMargin: 0
                        textStyle {
                            base: SystemDefaults.TextStyles.TitleText
                            color: Color.create(backend.primaryText)
                        }
                    }
                    Label {
                        visible: backend.loggedIn && (backend.userEmail.length > 0 || backend.userId.length > 0)
                        text: backend.userEmail.length > 0 ? backend.userEmail : ("ID: " + backend.userId)
                        textFormat: TextFormat.Plain
                        topMargin: ui.du(0.2)
                        bottomMargin: 0
                        textStyle {
                            base: SystemDefaults.TextStyles.SmallText
                            color: Color.create(backend.secondaryText)
                        }
                    }
                    Label {
                        text: backend.loggedIn ? (backend.connected ? (backend.e2eeConnected ? (backend.historyEnrolled ? (backend.i18n.e2eeConnected + " \u00B7 " + backend.i18n.e2eeUnlocked) : backend.i18n.e2eeConnected) : backend.statusText) : backend.statusText) : backend.i18n.signInOrCookies
                        multiline: true
                        topMargin: ui.du(0.25)
                        bottomMargin: 0
                        textStyle {
                            base: SystemDefaults.TextStyles.SmallText
                            color: Color.create(backend.loggedIn && backend.connected ? "#22C55E" : backend.secondaryText)
                        }
                    }
                }
            }

            StandardListItem {
                imageSource: "asset:///icons/ic_lock.png"
                title: backend.i18n.unlockE2ee
                description: backend.historyEnrolled ? backend.i18n.e2eeUnlocked : backend.i18n.e2eePinDesc
                enabled: backend.loggedIn && backend.e2eeConnected && !backend.historyEnrolled
                gestureHandlers: [
                    TapHandler {
                        onTapped: {
                            if (backend.loggedIn && backend.e2eeConnected && !backend.historyEnrolled && accountPage.sheet) {
                                accountPage.sheet.close();
                                accountPage.sheet.openPinRequested();
                            }
                        }
                    }
                ]
            }

            StandardListItem {
                imageSource: "asset:///icons/ic_refresh.png"
                title: backend.i18n.retryE2ee
                description: backend.e2eeStatus.length > 0 ? backend.e2eeStatus : (backend.e2eeConnected ? backend.i18n.e2eeConnected : backend.i18n.e2eeTapReconnect)
                enabled: backend.loggedIn
                gestureHandlers: [
                    TapHandler {
                        onTapped: {
                            if (backend.loggedIn) {
                                backend.reconnectE2EE();
                            }
                        }
                    }
                ]
            }

            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                leftPadding: ui.du(2.0)
                rightPadding: ui.du(2.0)
                topPadding: ui.du(1.4)
                bottomPadding: ui.du(1.4)
                layout: StackLayout {
                    orientation: LayoutOrientation.LeftToRight
                }

                Container {
                    layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                    verticalAlignment: VerticalAlignment.Center
                    rightPadding: ui.du(1.4)
                    layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                    Label {
                        text: backend.i18n.activeStatus
                        topMargin: 0
                        bottomMargin: 0
                        textStyle {
                            base: SystemDefaults.TextStyles.TitleText
                            color: Color.create(backend.primaryText)
                        }
                    }
                    Label {
                        text: backend.i18n.activeStatusDesc
                        multiline: true
                        topMargin: ui.du(0.3)
                        bottomMargin: 0
                        textStyle {
                            base: SystemDefaults.TextStyles.SmallText
                            color: Color.create(backend.secondaryText)
                        }
                    }
                }

                ToggleButton {
                    verticalAlignment: VerticalAlignment.Center
                    checked: backend.activeStatusVisible
                    onCheckedChanged: {
                        if (accountPage.ready && checked != backend.activeStatusVisible) {
                            backend.setActiveStatusVisible(checked);
                        }
                    }
                }
            }

            Container {
                visible: backend.savedAccounts.length > 0
                horizontalAlignment: HorizontalAlignment.Fill
                topPadding: ui.du(1.4)
                leftPadding: ui.du(2.0)
                rightPadding: ui.du(2.0)
                layout: StackLayout {
                    orientation: LayoutOrientation.TopToBottom
                }
                Label {
                    text: backend.i18n.savedAccounts
                    topMargin: 0
                    bottomMargin: ui.du(0.8)
                    textStyle {
                        base: SystemDefaults.TextStyles.SubtitleText
                        fontWeight: FontWeight.Bold
                        color: Color.create("#0084FF")
                    }
                }
                ListView {
                    id: accountsList
                    horizontalAlignment: HorizontalAlignment.Fill
                    preferredHeight: ui.du(savedAccountsModel.size() * 7.6)
                    dataModel: savedAccountsModel
                    function switchAcc(uid) {
                        if (accountPage.sheet) {
                            accountPage.sheet.close();
                        }
                        backend.switchAccount(uid);
                    }
                    function removeAcc(uid) {
                        backend.removeSavedAccount(uid);
                    }
                    onTriggered: {
                        var item = savedAccountsModel.data(indexPath);
                        if (item && item.id && item.id !== backend.userId) {
                            accountsList.switchAcc(item.id);
                        }
                    }
                    listItemComponents: [
                        ListItemComponent {
                            type: ""
                            Container {
                                id: accRow
                                horizontalAlignment: HorizontalAlignment.Fill
                                topPadding: ui.du(0.9)
                                bottomPadding: ui.du(0.9)
                                layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                                contextActions: [
                                    ActionSet {
                                        title: ListItemData.name || ""
                                        actions: [
                                            ActionItem {
                                                title: backend.i18n.switchAccount
                                                enabled: ListItemData.id !== backend.userId
                                                onTriggered: {
                                                    accRow.ListItem.view.switchAcc(ListItemData.id);
                                                }
                                            },
                                            ActionItem {
                                                title: backend.i18n.deleteLabel
                                                onTriggered: {
                                                    accRow.ListItem.view.removeAcc(ListItemData.id);
                                                }
                                            }
                                        ]
                                    }
                                ]
                                Container {
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    layout: StackLayout { orientation: LayoutOrientation.LeftToRight }
                                    Container {
                                        layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                                        layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                                        Label {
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
                                        Label {
                                            visible: ListItemData.email && ListItemData.email.length > 0
                                            text: ListItemData.email || ""
                                            textFormat: TextFormat.Plain
                                            topMargin: ui.du(0.2)
                                            bottomMargin: 0
                                            textStyle {
                                                fontSize: FontSize.XXSmall
                                                color: Color.create(backend.secondaryText)
                                            }
                                        }
                                    }
                                    Label {
                                        visible: ListItemData.id === backend.userId
                                        verticalAlignment: VerticalAlignment.Center
                                        text: "Active"
                                        textStyle {
                                            fontSize: FontSize.XSmall
                                            fontWeight: FontWeight.Bold
                                            color: Color.create("#0084FF")
                                        }
                                    }
                                }
                                Container {
                                    topMargin: ui.du(0.8)
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    preferredHeight: ui.px(1)
                                    background: Color.create(backend.dividerColor)
                                }
                            }
                        }
                    ]
                }
            }

            Container {
                visible: backend.loggedIn
                horizontalAlignment: HorizontalAlignment.Fill
                topPadding: ui.du(2.0)
                leftPadding: ui.du(2.0)
                rightPadding: ui.du(2.0)
                Button {
                    horizontalAlignment: HorizontalAlignment.Fill
                    text: backend.i18n.signOut
                    onClicked: {
                        if (accountPage.sheet) {
                            accountPage.sheet.close();
                            accountPage.sheet.logoutRequested();
                        }
                    }
                }
            }

            Container {
                visible: !backend.loggedIn
                horizontalAlignment: HorizontalAlignment.Fill
                topPadding: ui.du(2.0)
                leftPadding: ui.du(2.0)
                rightPadding: ui.du(2.0)
                Button {
                    horizontalAlignment: HorizontalAlignment.Fill
                    appearance: ControlAppearance.Primary
                    text: backend.i18n.signIn
                    onClicked: {
                        if (accountPage.sheet) {
                            accountPage.sheet.close();
                            accountPage.sheet.openLoginRequested();
                        }
                    }
                }
            }
        }
    }
}