import bb.cascades 1.4

Page {
    id: mediaPage
    property variant sheet: null
    property string activeTab: "photos"
    property bool hasItems: false
    property bool pageHasMore: false
    property string beforeTime: ""
    property string beforeId: ""
    property string threadId: ""

    onCreationCompleted: {
        mediaPage.threadId = backend.activeThreadId;
        mediaPage.loadTab("photos");
    }

    function loadTab(cat) {
        mediaPage.activeTab = cat;
        mediaModel.clear();
        mediaPage.beforeTime = "";
        mediaPage.beforeId = "";
        mediaPage.appendPage();
    }

    function appendPage() {
        if (backend.activeThreadId !== mediaPage.threadId) {
            mediaPage.hasItems = mediaModel.size() > 0;
            mediaPage.pageHasMore = false;
            return;
        }
        var page = backend.activeThreadSharedPage(mediaPage.activeTab, mediaPage.beforeTime, mediaPage.beforeId);
        var items = page.items || [];
        for (var i = 0; i < items.length; ++i) {
            mediaModel.append(items[i]);
        }
        mediaPage.beforeTime = page.beforeTime || "";
        mediaPage.beforeId = page.beforeId || "";
        mediaPage.hasItems = mediaModel.size() > 0;
        mediaPage.pageHasMore = !!page.hasMore;
    }

    titleBar: TitleBar {
        title: backend.i18n.mediaFilesLinks
        appearance: TitleBarAppearance.Plain
    }

    Container {
        horizontalAlignment: HorizontalAlignment.Fill
        verticalAlignment: VerticalAlignment.Fill
        background: backend.lightMode ? Color.White : Color.Black
        layout: StackLayout {
            orientation: LayoutOrientation.TopToBottom
        }

        Container {
            horizontalAlignment: HorizontalAlignment.Fill
            leftPadding: ui.du(2.4)
            rightPadding: ui.du(2.4)
            topPadding: ui.du(1.4)
            bottomPadding: ui.du(1.0)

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
                    mediaPage.loadTab(selectedValue);
                }
            }
        }

        Container {
            horizontalAlignment: HorizontalAlignment.Fill
            preferredHeight: ui.px(1)
            background: Color.create(backend.dividerColor)
        }

        Container {
            visible: !mediaPage.hasItems
            layoutProperties: StackLayoutProperties {
                spaceQuota: 1
            }
            horizontalAlignment: HorizontalAlignment.Fill
            layout: DockLayout {
            }

            Label {
                horizontalAlignment: HorizontalAlignment.Center
                verticalAlignment: VerticalAlignment.Center
                text: backend.i18n.noSharedItems
                textStyle {
                    fontSize: FontSize.Small
                    color: Color.create(backend.secondaryText)
                }
            }
        }

        ListView {
            id: mediaList
            visible: mediaPage.hasItems
            layoutProperties: StackLayoutProperties {
                spaceQuota: 1
            }
            horizontalAlignment: HorizontalAlignment.Fill
            dataModel: ArrayDataModel {
                id: mediaModel
            }

            function shortText(s, maxLen) {
                if (!s) {
                    return "";
                }
                var t = ("" + s).replace(/[\r\n]+/g, " ").replace(/^\s+|\s+$/g, "");
                if (t.length > maxLen) {
                    return t.substring(0, maxLen - 1) + "\u2026";
                }
                return t;
            }

            function cleanUrl(u) {
                if (!u) {
                    return "";
                }
                var s = ("" + u).replace(/^\s+|\s+$/g, "");
                s = s.replace(/^https?:\/\//i, "").replace(/^www\./i, "");
                while (s.length > 0 && s.charAt(s.length - 1) === "/") {
                    s = s.substring(0, s.length - 1);
                }
                return s;
            }

            function linkHost(u) {
                var s = mediaList.cleanUrl(u);
                var idx = s.search(/[/?#]/);
                if (idx >= 0) {
                    s = s.substring(0, idx);
                }
                return s;
            }

            function linkPreviewImg(item) {
                if (!item) {
                    return "";
                }
                if (item.link_image_url && item.link_image_url.length > 0) {
                    return item.link_image_url;
                }
                if (item.image_url && item.image_url.length > 0) {
                    return item.image_url;
                }
                return "";
            }

            function linkTitleText(item) {
                if (!item) {
                    return "";
                }
                if (item.link_title && item.link_title.length > 0) {
                    return mediaList.shortText(item.link_title, 60);
                }
                return mediaList.linkHost(item.link_url);
            }

            function linkUrlText(item) {
                if (!item) {
                    return "";
                }
                return mediaList.shortText(mediaList.cleanUrl(item.link_url), 48);
            }

            function openItem(item) {
                if (!item) {
                    return;
                }
                if (item.category === "links") {
                    if (item.link_url && item.link_url.length > 0) {
                        backend.openUrl(item.link_url);
                    }
                } else if (item.category === "files") {
                    if (mediaPage.threadId === backend.activeThreadId && item.id) {
                        backend.openSharedFile(item.id);
                    }
                } else {
                    if (mediaPage.sheet && item.image_url && item.image_url.length > 0) {
                        mediaPage.sheet.openImageRequested(item.image_url);
                    }
                }
            }

            listItemComponents: [
                ListItemComponent {
                    type: ""
                    Container {
                        id: mediaRow
                        horizontalAlignment: HorizontalAlignment.Fill
                        layout: StackLayout {
                            orientation: LayoutOrientation.TopToBottom
                        }
                        gestureHandlers: [
                            TapHandler {
                                onTapped: {
                                    mediaRow.ListItem.view.openItem(ListItemData);
                                }
                            }
                        ]

                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            leftPadding: ui.du(2.4)
                            rightPadding: ui.du(2.4)
                            topPadding: ui.du(1.4)
                            bottomPadding: ui.du(1.4)
                            layout: StackLayout {
                                orientation: LayoutOrientation.LeftToRight
                            }

                            // Photo thumbnail
                            Container {
                                visible: ListItemData.category === "photos" && !!(ListItemData.image_url && ListItemData.image_url.length > 0)
                                rightMargin: ui.du(1.8)
                                preferredWidth: ui.du(10.0)
                                preferredHeight: ui.du(10.0)
                                verticalAlignment: VerticalAlignment.Center
                                ImageView {
                                    imageSource: ListItemData.image_url
                                    loadEffect: ImageViewLoadEffect.None
                                    scalingMethod: ScalingMethod.AspectFill
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    verticalAlignment: VerticalAlignment.Fill
                                }
                            }

                            // Link preview thumbnail (with ic_link fallback)
                            Container {
                                visible: ListItemData.category === "links"
                                rightMargin: ui.du(1.8)
                                preferredWidth: ui.du(8.8)
                                preferredHeight: ui.du(8.8)
                                verticalAlignment: VerticalAlignment.Center
                                background: Color.create(backend.lightMode ? "#F3F4F6" : "#1F2937")
                                layout: DockLayout {
                                }
                                ImageView {
                                    visible: mediaRow.ListItem.view.linkPreviewImg(ListItemData).length > 0
                                    imageSource: mediaRow.ListItem.view.linkPreviewImg(ListItemData)
                                    loadEffect: ImageViewLoadEffect.None
                                    scalingMethod: ScalingMethod.AspectFill
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    verticalAlignment: VerticalAlignment.Fill
                                }
                                ImageView {
                                    visible: mediaRow.ListItem.view.linkPreviewImg(ListItemData).length == 0
                                    imageSource: "asset:///icons/ic_link.png"
                                    filterColor: Color.create(backend.lightMode ? "#111827" : "#F3F4F6")
                                    loadEffect: ImageViewLoadEffect.None
                                    scalingMethod: ScalingMethod.AspectFit
                                    preferredWidth: ui.du(4.2)
                                    preferredHeight: ui.du(4.2)
                                    horizontalAlignment: HorizontalAlignment.Center
                                    verticalAlignment: VerticalAlignment.Center
                                }
                            }

                            // File icon
                            ImageView {
                                visible: ListItemData.category === "files"
                                imageSource: "asset:///icons/ic_attach.png"
                                filterColor: Color.create(backend.lightMode ? "#111827" : "#F3F4F6")
                                loadEffect: ImageViewLoadEffect.None
                                scalingMethod: ScalingMethod.AspectFit
                                preferredWidth: ui.du(5.2)
                                preferredHeight: ui.du(5.2)
                                rightMargin: ui.du(1.8)
                                verticalAlignment: VerticalAlignment.Center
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
                                    topMargin: 0
                                    bottomMargin: 0
                                    text: ListItemData.category === "links"
                                        ? mediaRow.ListItem.view.linkTitleText(ListItemData)
                                        : (ListItemData.category === "files"
                                            ? (ListItemData.file_name || "")
                                            : (backend.i18n.photoFromPrefix + ListItemData.sender_name))
                                    textFormat: TextFormat.Plain
                                    multiline: true
                                    textStyle {
                                        fontSize: FontSize.Medium
                                        fontWeight: FontWeight.Normal
                                        color: Color.create(backend.primaryText)
                                    }
                                }

                                Label {
                                    topMargin: ui.du(0.15)
                                    bottomMargin: 0
                                    text: ListItemData.category === "links"
                                        ? mediaRow.ListItem.view.linkUrlText(ListItemData)
                                        : (ListItemData.sender_name + "  \u00B7  " + ListItemData.timeLabel + (ListItemData.file_size_label ? ("  \u00B7  " + ListItemData.file_size_label) : ""))
                                    textFormat: TextFormat.Plain
                                    multiline: ListItemData.category !== "links"
                                    textStyle {
                                        fontSize: FontSize.XSmall
                                        color: Color.create(backend.secondaryText)
                                    }
                                }
                            }

                            Label {
                                text: "\u203A"
                                leftMargin: ui.du(0.8)
                                verticalAlignment: VerticalAlignment.Center
                                textStyle {
                                    fontSize: FontSize.Large
                                    color: Color.create(backend.secondaryText)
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
                    }
                }
            ]
        }
        Button {
            visible: mediaPage.pageHasMore
            horizontalAlignment: HorizontalAlignment.Center
            text: backend.i18n.loadMore
            onClicked: mediaPage.appendPage()
        }
    }
}
