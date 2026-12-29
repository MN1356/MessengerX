import bb.cascades 1.4

Page {
    id: communityPage
    property variant emojiStyle: null
    property string boundCommunityId: ""

    signal openThreadRequested(string tid, string tname, bool enc)

    titleBar: TitleBar {
        title: backend.activeCommunityName
    }

    Container {
        horizontalAlignment: HorizontalAlignment.Fill
        verticalAlignment: VerticalAlignment.Fill
        background: Color.create(backend.pageBg)

        ListView {
            id: communityList
            dataModel: backend.communityThreadsModel
            property variant emojiStyle: communityPage.emojiStyle
            horizontalAlignment: HorizontalAlignment.Fill
            verticalAlignment: VerticalAlignment.Fill
            scrollRole: ScrollRole.Main

            listItemComponents: [
                ListItemComponent {
                    type: ""
                    Container {
                        id: subRow
                        horizontalAlignment: HorizontalAlignment.Fill
                        minHeight: backend.compactMode ? ui.du(9.4) : ui.du(15.6)
                        background: Color.Transparent
                        layout: DockLayout {
                        }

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
                                            base: subRow.ListItem.view ? subRow.ListItem.view.emojiStyle : SystemDefaults.TextStyles.BodyText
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

                                    Label {
                                        text: ListItemData.snippet
                                        multiline: false
                                        topMargin: 0
                                        bottomMargin: 0
                                        verticalAlignment: VerticalAlignment.Center
                                        layoutProperties: StackLayoutProperties {
                                            spaceQuota: 1
                                        }
                                        textStyle {
                                            base: subRow.ListItem.view ? subRow.ListItem.view.emojiStyle : SystemDefaults.TextStyles.BodyText
                                            fontSize: FontSize.PercentageValue
                                            fontSizeValue: backend.menuFontPercent * (backend.compactMode ? 0.75 : 0.85)
                                            fontWeight: (ListItemData.unread_count > 0 || !!ListItemData.has_draft) ? FontWeight.Bold : FontWeight.Normal
                                            color: ListItemData.has_draft ? Color.create("#EF4444") : (ListItemData.unread_count > 0 ? Color.create(backend.primaryText) : Color.create(backend.secondaryText))
                                        }
                                    }

                                    Container {
                                        visible: ListItemData.unread_label && ListItemData.unread_label.length > 0
                                        leftMargin: ui.du(0.8)
                                        verticalAlignment: VerticalAlignment.Center
                                        preferredWidth: (ListItemData.unread_label && ListItemData.unread_label.length > 1) ? ui.du(4.6) : ui.du(3.6)
                                        preferredHeight: ui.du(3.6)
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
                                                fontSize: FontSize.XXSmall
                                                fontWeight: FontWeight.Bold
                                                textAlign: TextAlign.Center
                                                color: Color.White
                                            }
                                        }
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
                if (item && item.id) {
                    communityPage.openThreadRequested(item.id, item.name || "", !!item.encrypted);
                }
            }
        }
    }
}
