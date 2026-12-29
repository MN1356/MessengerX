import bb.cascades 1.4

Sheet {
    id: newChatSheet
    property real z: (backend.deviceModel.indexOf("Passport") >= 0 ? 1.16 : 1.0)
    property string hairlineColor: backend.lightMode ? "#E6E6E6" : "#242424"
    property bool groupMode: false
    property variant selectedIds: []
    property variant selectedNames: []
    property string selectedMarker: "|"
    signal threadSelected(string threadId, string threadName)

    function toggleMember(cid, cname) {
        var ids = [];
        var names = [];
        var found = false;
        var i = 0;
        for (i = 0; i < newChatSheet.selectedIds.length; i++) {
            if ("" + newChatSheet.selectedIds[i] == "" + cid) {
                found = true;
            } else {
                ids.push(newChatSheet.selectedIds[i]);
                names.push(newChatSheet.selectedNames[i]);
            }
        }
        if (!found) {
            ids.push("" + cid);
            names.push("" + cname);
        }
        newChatSheet.selectedIds = ids;
        newChatSheet.selectedNames = names;
        newChatSheet.selectedMarker = ids.length > 0 ? ("|" + ids.join("|") + "|") : "|";
    }

    function clearSelection() {
        newChatSheet.selectedIds = [];
        newChatSheet.selectedNames = [];
        newChatSheet.selectedMarker = "|";
    }

    onOpened: {
        newChatField.requestFocus();
    }

    onClosed: {
        newChatSheet.destroy();
    }

    Page {
        titleBar: TitleBar {
            title: newChatSheet.groupMode ? backend.i18n.createGroup : backend.i18n.newChat
            dismissAction: ActionItem {
                title: backend.i18n.cancel
                onTriggered: {
                    newChatSheet.close();
                }
            }
            acceptAction: ActionItem {
                title: newChatSheet.selectedIds.length > 0 ? (backend.i18n.create + " (" + newChatSheet.selectedIds.length + ")") : backend.i18n.create
                enabled: backend.connected && newChatSheet.groupMode && newChatSheet.selectedIds.length >= 2
                onTriggered: {
                    backend.createGroup(newChatSheet.selectedIds, groupNameField.text);
                    newChatSheet.close();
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

            // Sticky Messenger "To:" bar + optional Group controls
            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                background: Color.create(backend.surfaceBg)
                leftPadding: ui.du(1.8 * newChatSheet.z)
                rightPadding: ui.du(1.8 * newChatSheet.z)
                topPadding: ui.du(0.9 * newChatSheet.z)
                bottomPadding: ui.du(0.9 * newChatSheet.z)
                layout: StackLayout {
                    orientation: LayoutOrientation.TopToBottom
                }

                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    layout: StackLayout {
                        orientation: LayoutOrientation.LeftToRight
                    }

                    Label {
                        text: backend.i18n.toLabel
                        verticalAlignment: VerticalAlignment.Center
                        rightMargin: ui.du(1.0 * newChatSheet.z)
                        topMargin: 0
                        bottomMargin: 0
                        textStyle {
                            fontSize: FontSize.Medium
                            color: Color.create(backend.secondaryText)
                        }
                    }

                    TextField {
                        id: newChatField
                        layoutProperties: StackLayoutProperties {
                            spaceQuota: 1
                        }
                        hintText: backend.i18n.searchContacts
                        input {
                            submitKey: SubmitKey.Search
                            flags: TextInputFlag.AutoCorrectionOff | TextInputFlag.PredictionOff
                            onSubmitted: {
                                backend.searchContacts(text);
                            }
                        }
                        onTextChanging: {
                            backend.searchContacts(text);
                        }
                    }

                    ActivityIndicator {
                        running: backend.contactSearching
                        visible: backend.contactSearching
                        preferredWidth: ui.du(3.2 * newChatSheet.z)
                        preferredHeight: ui.du(3.2 * newChatSheet.z)
                        leftMargin: ui.du(0.8 * newChatSheet.z)
                        verticalAlignment: VerticalAlignment.Center
                    }
                }

                Container {
                    visible: newChatSheet.groupMode
                    horizontalAlignment: HorizontalAlignment.Fill
                    topPadding: ui.du(0.8 * newChatSheet.z)
                    layout: StackLayout {
                        orientation: LayoutOrientation.TopToBottom
                    }

                    TextField {
                        id: groupNameField
                        hintText: backend.i18n.groupNameHint
                    }

                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        topPadding: ui.du(0.7 * newChatSheet.z)
                        layout: StackLayout {
                            orientation: LayoutOrientation.LeftToRight
                        }

                        Container {
                            leftPadding: ui.du(1.2 * newChatSheet.z)
                            rightPadding: ui.du(1.2 * newChatSheet.z)
                            topPadding: ui.du(0.45 * newChatSheet.z)
                            bottomPadding: ui.du(0.45 * newChatSheet.z)
                            verticalAlignment: VerticalAlignment.Center
                            background: Color.create("#0084FF")
                            gestureHandlers: [
                                TapHandler {
                                    onTapped: {
                                        newChatSheet.groupMode = false;
                                        newChatSheet.clearSelection();
                                    }
                                }
                            ]
                            Label {
                                text: "\u2715  " + backend.i18n.createGroup
                                topMargin: 0
                                bottomMargin: 0
                                textStyle {
                                    fontSize: FontSize.XSmall
                                    fontWeight: FontWeight.Bold
                                    color: Color.White
                                }
                            }
                        }

                        Container {
                            visible: newChatSheet.selectedNames.length > 0
                            leftMargin: ui.du(1.0 * newChatSheet.z)
                            verticalAlignment: VerticalAlignment.Center
                            layoutProperties: StackLayoutProperties {
                                spaceQuota: 1
                            }
                            layout: StackLayout {
                                orientation: LayoutOrientation.LeftToRight
                            }

                            Label {
                                layoutProperties: StackLayoutProperties {
                                    spaceQuota: 1
                                }
                                verticalAlignment: VerticalAlignment.Center
                                topMargin: 0
                                bottomMargin: 0
                                multiline: false
                                text: newChatSheet.selectedNames.join(", ")
                                textFormat: TextFormat.Plain
                                textStyle {
                                    fontSize: FontSize.XSmall
                                    fontWeight: FontWeight.Bold
                                    color: Color.create("#0084FF")
                                }
                            }

                            Container {
                                leftPadding: ui.du(0.9 * newChatSheet.z)
                                rightPadding: ui.du(0.5 * newChatSheet.z)
                                topPadding: ui.du(0.35 * newChatSheet.z)
                                bottomPadding: ui.du(0.35 * newChatSheet.z)
                                verticalAlignment: VerticalAlignment.Center
                                gestureHandlers: [
                                    TapHandler {
                                        onTapped: {
                                            newChatSheet.clearSelection();
                                        }
                                    }
                                ]
                                Label {
                                    text: "\u2715"
                                    topMargin: 0
                                    bottomMargin: 0
                                    textStyle {
                                        fontSize: FontSize.XSmall
                                        fontWeight: FontWeight.Bold
                                        color: Color.create(backend.secondaryText)
                                    }
                                }
                            }
                        }
                    }
                }
            }

            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                preferredHeight: ui.px(1)
                background: Color.create(newChatSheet.hairlineColor)
            }

            // Messenger Android/iOS "Create a new group" row
            Container {
                visible: !newChatSheet.groupMode && newChatField.text.length == 0
                horizontalAlignment: HorizontalAlignment.Fill
                layout: StackLayout {
                    orientation: LayoutOrientation.TopToBottom
                }

                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    leftPadding: ui.du(1.8 * newChatSheet.z)
                    rightPadding: ui.du(1.8 * newChatSheet.z)
                    topPadding: ui.du(1.1 * newChatSheet.z)
                    bottomPadding: ui.du(1.1 * newChatSheet.z)
                    layout: StackLayout {
                        orientation: LayoutOrientation.LeftToRight
                    }
                    gestureHandlers: [
                        TapHandler {
                            onTapped: {
                                newChatSheet.groupMode = true;
                            }
                        }
                    ]

                    Container {
                        preferredWidth: ui.du(5.8 * newChatSheet.z)
                        preferredHeight: ui.du(5.8 * newChatSheet.z)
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
                        ImageView {
                            imageSource: "asset:///icons/ic_account.png"
                            filterColor: Color.White
                            loadEffect: ImageViewLoadEffect.None
                            preferredWidth: ui.du(3.0 * newChatSheet.z)
                            preferredHeight: ui.du(3.0 * newChatSheet.z)
                            scalingMethod: ScalingMethod.AspectFit
                            horizontalAlignment: HorizontalAlignment.Center
                            verticalAlignment: VerticalAlignment.Center
                        }
                    }

                    Container {
                        leftMargin: ui.du(1.4 * newChatSheet.z)
                        verticalAlignment: VerticalAlignment.Center
                        layoutProperties: StackLayoutProperties {
                            spaceQuota: 1
                        }
                        layout: StackLayout {
                            orientation: LayoutOrientation.TopToBottom
                        }

                        Label {
                            text: backend.i18n.createGroup
                            topMargin: 0
                            bottomMargin: 0
                            multiline: false
                            textFormat: TextFormat.Plain
                            textStyle {
                                fontSize: FontSize.Medium
                                fontWeight: FontWeight.Bold
                                color: Color.create(backend.primaryText)
                            }
                        }

                        Label {
                            text: backend.i18n.createGroupSubtitle
                            topMargin: ui.du(0.2)
                            bottomMargin: 0
                            multiline: false
                            textFormat: TextFormat.Plain
                            textStyle {
                                fontSize: FontSize.XSmall
                                color: Color.create(backend.secondaryText)
                            }
                        }
                    }

                    Label {
                        text: "\u203A"
                        verticalAlignment: VerticalAlignment.Center
                        leftMargin: ui.du(0.8 * newChatSheet.z)
                        topMargin: 0
                        bottomMargin: 0
                        textStyle {
                            fontSize: FontSize.Large
                            color: Color.create(backend.secondaryText)
                        }
                    }
                }

                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    preferredHeight: ui.px(1)
                    background: Color.create(newChatSheet.hairlineColor)
                }
            }

            // Contacts / Search Results List + Empty State
            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                layoutProperties: StackLayoutProperties {
                    spaceQuota: 1
                }
                layout: DockLayout {
                }

                ListView {
                    id: contactsList
                    property bool groupMode: newChatSheet.groupMode
                    property string selectedMarker: newChatSheet.selectedMarker
                    property real scaleZ: newChatSheet.z
                    property string hairlineColor: newChatSheet.hairlineColor
                    dataModel: backend.contactsModel
                    scrollRole: ScrollRole.Main
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                    onTriggered: {
                        var item = dataModel.data(indexPath);
                        if (item && !item.is_header && item.id) {
                            if (newChatSheet.groupMode) {
                                newChatSheet.toggleMember(item.id, item.name || "");
                            } else {
                                newChatSheet.threadSelected("" + item.id, "" + item.name);
                                newChatSheet.close();
                            }
                        }
                    }
                    listItemComponents: [
                        ListItemComponent {
                            type: ""
                            Container {
                                id: contactRow
                                horizontalAlignment: HorizontalAlignment.Fill
                                layout: StackLayout {
                                    orientation: LayoutOrientation.TopToBottom
                                }

                                // Native BB10 Section Header
                                Container {
                                    visible: !!ListItemData.is_header
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    Header {
                                        title: ListItemData.header_title || ""
                                    }
                                }

                                // Contact Row
                                Container {
                                    visible: !ListItemData.is_header
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    layout: StackLayout {
                                        orientation: LayoutOrientation.TopToBottom
                                    }

                                    Container {
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        leftPadding: ui.du(1.8 * (contactRow.ListItem.view ? contactRow.ListItem.view.scaleZ : 1.0))
                                        rightPadding: ui.du(1.8 * (contactRow.ListItem.view ? contactRow.ListItem.view.scaleZ : 1.0))
                                        topPadding: ui.du(0.95 * (contactRow.ListItem.view ? contactRow.ListItem.view.scaleZ : 1.0))
                                        bottomPadding: ui.du(0.95 * (contactRow.ListItem.view ? contactRow.ListItem.view.scaleZ : 1.0))
                                        layout: StackLayout {
                                            orientation: LayoutOrientation.LeftToRight
                                        }

                                        // Circular Avatar + Presence Dot
                                        Container {
                                            preferredWidth: ui.du(6.0 * (contactRow.ListItem.view ? contactRow.ListItem.view.scaleZ : 1.0))
                                            preferredHeight: ui.du(6.0 * (contactRow.ListItem.view ? contactRow.ListItem.view.scaleZ : 1.0))
                                            verticalAlignment: VerticalAlignment.Center
                                            layout: DockLayout {
                                            }

                                            ImageView {
                                                visible: !ListItemData.avatar_url || ListItemData.avatar_url.length == 0
                                                imageSource: "asset:///icons/circle.png"
                                                filterColor: ListItemData.avatar_bg ? Color.create(ListItemData.avatar_bg) : Color.create("#0084FF")
                                                loadEffect: ImageViewLoadEffect.None
                                                horizontalAlignment: HorizontalAlignment.Fill
                                                verticalAlignment: VerticalAlignment.Fill
                                            }

                                            Label {
                                                visible: !ListItemData.avatar_url || ListItemData.avatar_url.length == 0
                                                horizontalAlignment: HorizontalAlignment.Center
                                                verticalAlignment: VerticalAlignment.Center
                                                topMargin: 0
                                                bottomMargin: 0
                                                text: ListItemData.initials || "?"
                                                textStyle {
                                                    fontSize: FontSize.Medium
                                                    fontWeight: FontWeight.Bold
                                                    color: Color.White
                                                }
                                            }

                                            ImageView {
                                                visible: ListItemData.avatar_url && ListItemData.avatar_url.length > 0
                                                imageSource: ListItemData.avatar_url
                                                loadEffect: ImageViewLoadEffect.None
                                                scalingMethod: ScalingMethod.AspectFill
                                                preferredWidth: ui.du(6.0 * (contactRow.ListItem.view ? contactRow.ListItem.view.scaleZ : 1.0))
                                                preferredHeight: ui.du(6.0 * (contactRow.ListItem.view ? contactRow.ListItem.view.scaleZ : 1.0))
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
                                                visible: !!ListItemData.online
                                                horizontalAlignment: HorizontalAlignment.Right
                                                verticalAlignment: VerticalAlignment.Bottom
                                                preferredWidth: ui.du(2.1 * (contactRow.ListItem.view ? contactRow.ListItem.view.scaleZ : 1.0))
                                                preferredHeight: ui.du(2.1 * (contactRow.ListItem.view ? contactRow.ListItem.view.scaleZ : 1.0))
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
                                                    preferredWidth: ui.du(1.5 * (contactRow.ListItem.view ? contactRow.ListItem.view.scaleZ : 1.0))
                                                    preferredHeight: ui.du(1.5 * (contactRow.ListItem.view ? contactRow.ListItem.view.scaleZ : 1.0))
                                                    horizontalAlignment: HorizontalAlignment.Center
                                                    verticalAlignment: VerticalAlignment.Center
                                                }
                                            }
                                        }

                                        // Name & Subtitle
                                        Container {
                                            leftMargin: ui.du(1.4 * (contactRow.ListItem.view ? contactRow.ListItem.view.scaleZ : 1.0))
                                            verticalAlignment: VerticalAlignment.Center
                                            layoutProperties: StackLayoutProperties {
                                                spaceQuota: 1
                                            }
                                            layout: StackLayout {
                                                orientation: LayoutOrientation.TopToBottom
                                            }

                                            Label {
                                                text: ListItemData.name || ""
                                                textFormat: TextFormat.Plain
                                                multiline: false
                                                topMargin: 0
                                                bottomMargin: 0
                                                textStyle {
                                                    fontSize: FontSize.Medium
                                                    fontWeight: FontWeight.Bold
                                                    color: Color.create(backend.primaryText)
                                                }
                                            }

                                            Label {
                                                visible: ListItemData.subtitle && ListItemData.subtitle.length > 0
                                                text: ListItemData.subtitle || ""
                                                textFormat: TextFormat.Plain
                                                multiline: false
                                                topMargin: ui.du(0.15)
                                                bottomMargin: 0
                                                textStyle {
                                                    fontSize: FontSize.XSmall
                                                    color: ListItemData.online ? Color.create("#22C55E") : Color.create(backend.secondaryText)
                                                }
                                            }
                                        }

                                        // BBM / Messenger circular selection check
                                        Container {
                                            visible: contactRow.ListItem.view && contactRow.ListItem.view.groupMode
                                            leftMargin: ui.du(1.0 * (contactRow.ListItem.view ? contactRow.ListItem.view.scaleZ : 1.0))
                                            verticalAlignment: VerticalAlignment.Center
                                            preferredWidth: ui.du(2.8 * (contactRow.ListItem.view ? contactRow.ListItem.view.scaleZ : 1.0))
                                            preferredHeight: ui.du(2.8 * (contactRow.ListItem.view ? contactRow.ListItem.view.scaleZ : 1.0))
                                            layout: DockLayout {
                                            }

                                            ImageView {
                                                visible: contactRow.ListItem.view && contactRow.ListItem.view.selectedMarker.indexOf("|" + ListItemData.id + "|") >= 0
                                                imageSource: "asset:///icons/circle.png"
                                                filterColor: Color.create("#0084FF")
                                                loadEffect: ImageViewLoadEffect.None
                                                horizontalAlignment: HorizontalAlignment.Fill
                                                verticalAlignment: VerticalAlignment.Fill
                                            }

                                            Label {
                                                visible: contactRow.ListItem.view && contactRow.ListItem.view.selectedMarker.indexOf("|" + ListItemData.id + "|") >= 0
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

                                            ImageView {
                                                visible: !contactRow.ListItem.view || contactRow.ListItem.view.selectedMarker.indexOf("|" + ListItemData.id + "|") < 0
                                                imageSource: "asset:///icons/avatar_ring.png"
                                                filterColor: Color.create(backend.secondaryText)
                                                loadEffect: ImageViewLoadEffect.None
                                                horizontalAlignment: HorizontalAlignment.Fill
                                                verticalAlignment: VerticalAlignment.Fill
                                            }
                                        }
                                    }

                                    Container {
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        leftMargin: ui.du(9.2 * (contactRow.ListItem.view ? contactRow.ListItem.view.scaleZ : 1.0))
                                        preferredHeight: ui.px(1)
                                        background: Color.create(contactRow.ListItem.view ? contactRow.ListItem.view.hairlineColor : "#222222")
                                    }
                                }
                            }
                        }
                    ]
                }

                Label {
                    visible: !backend.contactSearching && contactsList.dataModel.size() == 0 && newChatField.text.length > 0
                    horizontalAlignment: HorizontalAlignment.Center
                    verticalAlignment: VerticalAlignment.Center
                    leftMargin: ui.du(3.0)
                    rightMargin: ui.du(3.0)
                    multiline: true
                    text: backend.i18n.noContactsFound
                    textStyle {
                        fontSize: FontSize.Medium
                        color: Color.create(backend.secondaryText)
                        textAlign: TextAlign.Center
                    }
                }
            }
        }
    }
}
