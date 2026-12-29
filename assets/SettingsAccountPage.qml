import bb.cascades 1.4

Page {
    id: accountPage
    property variant sheet
    property bool ready: false

    titleBar: TitleBar {
        title: backend.i18n.secAccountSecurity
    }

    function cleanup() {
        backend.savedAccountsChanged.disconnect(accountPage.syncAccounts);
    }

    onCreationCompleted: {
        ready = true;
        backend.savedAccountsChanged.connect(accountPage.syncAccounts);
        accountPage.syncAccounts();
    }

    function syncAccounts() {
        if (typeof savedAccountsModel === "undefined" || !savedAccountsModel) {
            return;
        }
        savedAccountsModel.clear();
        var list = backend.savedAccounts;
        if (list && list.length > 0) {
            savedAccountsModel.append(list);
        }
    }

    attachedObjects: [
        ArrayDataModel {
            id: savedAccountsModel
        },
        Sheet {
            id: pinConfigSheet
            peekEnabled: false
            property string mode: "set"

            function openFor(m) {
                mode = m;
                pinConfigOtp.clear();
                pinConfigErrLabel.text = "";
                pinConfigSheet.open();
                pinConfigOtp.focusInput();
            }

            function submit(pin) {
                var p = (pin && pin.length > 0) ? pin : pinConfigOtp.value;
                if (mode === "disable") {
                    if (backend.disableAppLock(p)) {
                        pinConfigSheet.close();
                    } else {
                        pinConfigErrLabel.text = backend.i18n.wrongPin;
                        pinConfigOtp.clear();
                        pinConfigOtp.focusInput();
                    }
                } else {
                    if (backend.setAppLockPin(p)) {
                        pinConfigSheet.close();
                    } else {
                        pinConfigErrLabel.text = backend.i18n.pinTooShort;
                        pinConfigOtp.clear();
                        pinConfigOtp.focusInput();
                    }
                }
            }

            Page {
                titleBar: TitleBar {
                    title: pinConfigSheet.mode === "disable"
                        ? backend.i18n.disablePin
                        : (backend.appLockEnabled ? backend.i18n.changePin : backend.i18n.setPin)
                    dismissAction: ActionItem {
                        title: backend.i18n.cancel
                        onTriggered: pinConfigSheet.close()
                    }
                }
                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                    background: Color.create(backend.pageBg)
                    leftPadding: ui.du(3.2)
                    rightPadding: ui.du(3.2)
                    topPadding: ui.du(3.2)
                    layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                    PinOtpInput {
                        id: pinConfigOtp
                        topMargin: ui.du(1.6)
                        onSubmitted: {
                            pinConfigSheet.submit(pin);
                        }
                    }
                    Label {
                        id: pinConfigErrLabel
                        text: ""
                        multiline: true
                        topMargin: ui.du(0.8)
                        horizontalAlignment: HorizontalAlignment.Center
                        textStyle {
                            fontSize: FontSize.Small
                            color: Color.create("#EF4444")
                        }
                    }
                    Button {
                        topMargin: ui.du(1.8)
                        horizontalAlignment: HorizontalAlignment.Fill
                        appearance: ControlAppearance.Primary
                        enabled: pinConfigOtp.value.length == 6
                        text: pinConfigSheet.mode === "disable"
                            ? backend.i18n.disablePin
                            : (backend.appLockEnabled ? backend.i18n.changePin : backend.i18n.setPin)
                        onClicked: pinConfigSheet.submit(pinConfigOtp.value)
                    }
                }
            }
        }
    ]

    ScrollView {
        scrollRole: ScrollRole.Main
        scrollViewProperties.scrollMode: ScrollMode.Vertical
        horizontalAlignment: HorizontalAlignment.Fill
        verticalAlignment: VerticalAlignment.Fill

        Container {
            horizontalAlignment: HorizontalAlignment.Fill
            background: Color.create(backend.pageBg)
            bottomPadding: ui.du(2.5)

            // Account Summary Header
            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                leftPadding: ui.du(2.4)
                rightPadding: ui.du(2.4)
                topPadding: ui.du(1.8)
                bottomPadding: ui.du(1.6)
                layout: StackLayout {
                    orientation: LayoutOrientation.LeftToRight
                }

                Container {
                    verticalAlignment: VerticalAlignment.Center
                    rightMargin: ui.du(1.6)
                    preferredWidth: ui.du(8.0)
                    preferredHeight: ui.du(8.0)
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
                                fontSize: FontSize.PercentageValue
                                fontSizeValue: backend.menuFontPercent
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
                            fontSize: FontSize.Large
                            fontWeight: FontWeight.Bold
                            color: Color.create(backend.primaryText)
                        }
                    }
                    Label {
                        visible: backend.loggedIn && (backend.userUsername.length > 0 || backend.userId.length > 0)
                        text: backend.userUsername.length > 0 ? ("@" + backend.userUsername) : ("ID: " + backend.userId)
                        textFormat: TextFormat.Plain
                        topMargin: ui.du(0.15)
                        bottomMargin: 0
                        textStyle {
                            fontSize: FontSize.PercentageValue
                            fontSizeValue: backend.menuFontPercent * 0.75
                            color: Color.create(backend.secondaryText)
                        }
                    }
                    Label {
                        text: backend.loggedIn ? (backend.connected ? (backend.e2eeConnected ? (backend.historyEnrolled ? (backend.i18n.e2eeConnected + " \u00B7 " + backend.i18n.e2eeUnlocked) : backend.i18n.e2eeConnected) : backend.statusText) : backend.statusText) : backend.i18n.signInOrCookies
                        multiline: true
                        topMargin: ui.du(0.2)
                        bottomMargin: 0
                        textStyle {
                            fontSize: FontSize.PercentageValue
                            fontSizeValue: backend.menuFontPercent * 0.75
                            color: Color.create(backend.secondaryText)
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
                iconSource: "asset:///icons/ic_lock.png"
                title: backend.i18n.unlockE2ee
                description: backend.historyEnrolled ? backend.i18n.e2eeUnlocked : backend.i18n.e2eePinDesc
                rowEnabled: backend.loggedIn && backend.e2eeConnected && !backend.historyEnrolled
                onClicked: {
                    if (backend.loggedIn && backend.e2eeConnected && !backend.historyEnrolled && accountPage.sheet) {
                        accountPage.sheet.close();
                        accountPage.sheet.openPinRequested();
                    }
                }
            }

            SettingsRow {
                iconSource: "asset:///icons/ic_refresh.png"
                title: backend.i18n.retryE2ee
                description: backend.e2eeStatus.length > 0 ? backend.e2eeStatus : (backend.e2eeConnected ? backend.i18n.e2eeConnected : backend.i18n.e2eeTapReconnect)
                rowEnabled: backend.loggedIn
                onClicked: {
                    if (backend.loggedIn) {
                        backend.reconnectE2EE();
                    }
                }
            }

            // Inline Toggle: Active Status
            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                leftPadding: ui.du(2.4)
                rightPadding: ui.du(2.4)
                topPadding: ui.du(1.4)
                bottomPadding: ui.du(1.4)
                layout: StackLayout {
                    orientation: LayoutOrientation.LeftToRight
                }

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
                    rightPadding: ui.du(1.4)
                    layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                    Label {
                        text: backend.i18n.activeStatus
                        topMargin: 0
                        bottomMargin: 0
                        textStyle {
                            fontSize: FontSize.PercentageValue
                            fontSizeValue: backend.menuFontPercent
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
                            fontSize: FontSize.PercentageValue
                            fontSizeValue: backend.menuFontPercent * 0.75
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
                horizontalAlignment: HorizontalAlignment.Fill
                leftPadding: ui.du(2.4)
                rightPadding: ui.du(2.4)
                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    preferredHeight: ui.px(1)
                    background: Color.create(backend.dividerColor)
                }
            }

            // Inline Toggle: Read Receipts
            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                leftPadding: ui.du(2.4)
                rightPadding: ui.du(2.4)
                topPadding: ui.du(1.4)
                bottomPadding: ui.du(1.4)
                layout: StackLayout {
                    orientation: LayoutOrientation.LeftToRight
                }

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
                    rightPadding: ui.du(1.4)
                    layout: StackLayout { orientation: LayoutOrientation.TopToBottom }
                    Label {
                        text: backend.i18n.readReceipts
                        topMargin: 0
                        bottomMargin: 0
                        textStyle {
                            fontSize: FontSize.PercentageValue
                            fontSizeValue: backend.menuFontPercent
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
                            fontSize: FontSize.PercentageValue
                            fontSizeValue: backend.menuFontPercent * 0.75
                            color: Color.create(backend.secondaryText)
                        }
                    }
                }

                ToggleButton {
                    verticalAlignment: VerticalAlignment.Center
                    checked: backend.sendReadReceipts
                    onCheckedChanged: {
                        if (accountPage.ready && checked != backend.sendReadReceipts) {
                            backend.setSendReadReceipts(checked);
                        }
                    }
                }
            }

            // App Lock (Local PIN)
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
                iconSource: "asset:///icons/ic_lock.png"
                title: backend.i18n.appLock
                description: backend.appLockEnabled ? backend.i18n.changePin : backend.i18n.setPin
                showChevron: true
                onClicked: {
                    pinConfigSheet.openFor("set");
                }
            }

            Container {
                visible: backend.appLockEnabled
                horizontalAlignment: HorizontalAlignment.Fill
                leftPadding: ui.du(2.4)
                rightPadding: ui.du(2.4)
                topPadding: ui.du(0.8)
                bottomPadding: ui.du(1.4)
                DropDown {
                    title: backend.i18n.autoLockDelay
                    horizontalAlignment: HorizontalAlignment.Fill
                    Option {
                        text: backend.i18n.autoLockImmediate
                        value: 0
                        selected: backend.appLockAutoSeconds === 0
                    }
                    Option {
                        text: backend.i18n.autoLock1Min
                        value: 60
                        selected: backend.appLockAutoSeconds === 60
                    }
                    Option {
                        text: backend.i18n.autoLock5Min
                        value: 300
                        selected: backend.appLockAutoSeconds === 300
                    }
                    onSelectedValueChanged: {
                        if (accountPage.ready && typeof selectedValue === "number" && selectedValue !== backend.appLockAutoSeconds) {
                            backend.setAppLockAutoSeconds(selectedValue);
                        }
                    }
                }
                Label {
                    text: backend.i18n.autoLockDelayDesc
                    textFormat: TextFormat.Plain
                    multiline: true
                    topMargin: ui.du(0.35)
                    bottomMargin: 0
                    textStyle {
                        fontSize: FontSize.PercentageValue
                        fontSizeValue: backend.menuFontPercent * 0.75
                        color: Color.create(backend.secondaryText)
                    }
                }
            }

            SettingsRow {
                visible: backend.appLockEnabled
                iconSource: "asset:///icons/ic_lock.png"
                title: backend.i18n.disablePin
                destructive: true
                onClicked: {
                    pinConfigSheet.openFor("disable");
                }
            }

            // Saved Accounts Section
            Container {
                visible: backend.savedAccounts.length > 0
                horizontalAlignment: HorizontalAlignment.Fill
                topPadding: ui.du(2.0)
                leftPadding: ui.du(2.4)
                rightPadding: ui.du(2.4)
                layout: StackLayout {
                    orientation: LayoutOrientation.TopToBottom
                }
                Label {
                    text: backend.i18n.savedAccounts.toUpperCase()
                    topMargin: 0
                    bottomMargin: ui.du(0.7)
                    textStyle {
                        fontSize: FontSize.PercentageValue
                        fontSizeValue: backend.menuFontPercent * 0.75
                        fontWeight: FontWeight.Normal
                        color: Color.create(backend.secondaryText)
                    }
                }
                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    preferredHeight: ui.px(1)
                    background: Color.create(backend.dividerColor)
                }
                ListView {
                    id: accountsList
                    scrollRole: ScrollRole.None
                    horizontalAlignment: HorizontalAlignment.Fill
                    preferredHeight: ui.du((backend.savedAccounts ? backend.savedAccounts.length : 0) * 9.8)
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
                                                fontSize: FontSize.PercentageValue
                                                fontSizeValue: backend.menuFontPercent
                                                fontWeight: FontWeight.Normal
                                                color: Color.create(backend.primaryText)
                                            }
                                        }
                                        Label {
                                            visible: (ListItemData.email && ListItemData.email.length > 0) || (ListItemData.id && ListItemData.id.length > 0)
                                            text: (ListItemData.id && ListItemData.id.length > 0) ? ("ID: " + ListItemData.id) : ListItemData.email
                                            textFormat: TextFormat.Plain
                                            topMargin: ui.du(0.15)
                                            bottomMargin: 0
                                            textStyle {
                                                fontSize: FontSize.PercentageValue
                                                fontSizeValue: backend.menuFontPercent * 0.75
                                                color: Color.create(backend.secondaryText)
                                            }
                                        }
                                    }
                                    Label {
                                        visible: ListItemData.id === backend.userId
                                        verticalAlignment: VerticalAlignment.Center
                                        text: backend.i18n.accountActive
                                        textStyle {
                                            fontSize: FontSize.PercentageValue
                                            fontSizeValue: backend.menuFontPercent * 0.75
                                            color: Color.create(backend.secondaryText)
                                        }
                                    }
                                }
                                Container {
                                    topMargin: ui.du(0.9)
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
                horizontalAlignment: HorizontalAlignment.Fill
                topPadding: ui.du(0.8)
                leftPadding: ui.du(2.4)
                rightPadding: ui.du(2.4)
                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    preferredHeight: ui.px(1)
                    background: Color.create(backend.dividerColor)
                }
            }

            SettingsRow {
                visible: backend.loggedIn
                iconSource: "asset:///icons/ic_logout.png"
                title: backend.i18n.signOut
                destructive: true
                showDivider: false
                onClicked: {
                    if (accountPage.sheet) {
                        accountPage.sheet.close();
                        accountPage.sheet.logoutRequested();
                    }
                }
            }

            SettingsRow {
                visible: !backend.loggedIn
                iconSource: "asset:///icons/ic_account.png"
                title: backend.i18n.signIn
                showDivider: false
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
