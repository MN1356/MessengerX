import bb.cascades 1.4

Sheet {
    id: callsSheet

    function syncCalls() {
        callsModel.clear();
        var list = backend.callHistory;
        if (list && list.length > 0) {
            callsModel.append(list);
        }
    }

    onCreationCompleted: {
        backend.callHistoryChanged.connect(callsSheet.syncCalls);
        callsSheet.syncCalls();
    }

    onClosed: {
        backend.callHistoryChanged.disconnect(callsSheet.syncCalls);
        callsSheet.destroy();
    }

    Page {
        titleBar: TitleBar {
            title: backend.i18n.callsHistory
            dismissAction: ActionItem {
                title: backend.i18n.close
                onTriggered: {
                    callsSheet.close();
                }
            }
        }

        Container {
            horizontalAlignment: HorizontalAlignment.Fill
            verticalAlignment: VerticalAlignment.Fill
            background: Color.create(backend.pageBg)
            layout: DockLayout {
            }

            Label {
                visible: !backend.callHistory || backend.callHistory.length === 0
                text: backend.i18n.noCallsYet
                horizontalAlignment: HorizontalAlignment.Center
                verticalAlignment: VerticalAlignment.Center
                textStyle {
                    fontSize: FontSize.Medium
                    color: Color.create(backend.secondaryText)
                }
            }

            ListView {
                id: callsList
                scrollRole: ScrollRole.Main
                horizontalAlignment: HorizontalAlignment.Fill
                verticalAlignment: VerticalAlignment.Fill
                dataModel: callsModel

                function startCall(tid, tname, enc, callType) {
                    callsSheet.close();
                    backend.startCallToThread(tid, tname, !!enc, callType);
                }

                onTriggered: {
                    var item = callsModel.data(indexPath);
                    if (item && item.thread_id) {
                        callsSheet.close();
                        backend.startCallToThread(item.thread_id, item.thread_name || "", !!item.encrypted, item.call_type || "voice");
                    }
                }

                listItemComponents: [
                    ListItemComponent {
                        type: ""
                        Container {
                            id: callRow
                            horizontalAlignment: HorizontalAlignment.Fill
                            background: Color.create(backend.pageBg)
                            layout: StackLayout {
                                orientation: LayoutOrientation.TopToBottom
                            }

                            Container {
                                horizontalAlignment: HorizontalAlignment.Fill
                                leftPadding: ui.du(1.6)
                                rightPadding: ui.du(1.4)
                                topPadding: ui.du(1.1)
                                bottomPadding: ui.du(1.1)
                                layout: StackLayout {
                                    orientation: LayoutOrientation.LeftToRight
                                }

                                Container {
                                    preferredWidth: ui.du(6.0)
                                    preferredHeight: ui.du(6.0)
                                    rightMargin: ui.du(1.4)
                                    verticalAlignment: VerticalAlignment.Center
                                    layout: DockLayout {
                                    }
                                    ImageView {
                                        visible: !ListItemData.avatar_url || ListItemData.avatar_url.length == 0
                                        imageSource: "asset:///icons/circle.png"
                                        filterColor: Color.create("#0084FF")
                                        loadEffect: ImageViewLoadEffect.None
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        verticalAlignment: VerticalAlignment.Fill
                                    }
                                    Label {
                                        visible: !ListItemData.avatar_url || ListItemData.avatar_url.length == 0
                                        text: ListItemData.initials || "?"
                                        horizontalAlignment: HorizontalAlignment.Center
                                        verticalAlignment: VerticalAlignment.Center
                                        textStyle {
                                            fontSize: FontSize.Medium
                                            fontWeight: FontWeight.Bold
                                            color: Color.White
                                        }
                                    }
                                    ImageView {
                                        visible: ListItemData.avatar_url && ListItemData.avatar_url.length > 0
                                        imageSource: ListItemData.avatar_url || ""
                                        loadEffect: ImageViewLoadEffect.None
                                        scalingMethod: ScalingMethod.AspectFill
                                        horizontalAlignment: HorizontalAlignment.Fill
                                        verticalAlignment: VerticalAlignment.Fill
                                    }
                                }

                                Container {
                                    verticalAlignment: VerticalAlignment.Center
                                    layoutProperties: StackLayoutProperties {
                                        spaceQuota: 1
                                    }
                                    layout: StackLayout {
                                        orientation: LayoutOrientation.TopToBottom
                                    }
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
                                        text: (ListItemData.text || "") + (ListItemData.timeLabel ? (" · " + ListItemData.timeLabel) : "")
                                        textFormat: TextFormat.Plain
                                        topMargin: ui.du(0.2)
                                        bottomMargin: 0
                                        textStyle {
                                            fontSize: FontSize.XSmall
                                            color: Color.create(ListItemData.call_missed ? "#EF4444" : backend.secondaryText)
                                        }
                                    }
                                }

                                Container {
                                    verticalAlignment: VerticalAlignment.Center
                                    preferredWidth: ui.du(5.4)
                                    preferredHeight: ui.du(5.4)
                                    rightMargin: ui.du(0.6)
                                    layout: DockLayout {
                                    }
                                    gestureHandlers: [
                                        TapHandler {
                                            onTapped: {
                                                callRow.ListItem.view.startCall(ListItemData.thread_id, ListItemData.thread_name, ListItemData.encrypted, "voice");
                                            }
                                        }
                                    ]
                                    ImageView {
                                        imageSource: "asset:///icons/ic_call.png"
                                        filterColor: Color.create("#0084FF")
                                        loadEffect: ImageViewLoadEffect.None
                                        preferredWidth: ui.du(4.0)
                                        preferredHeight: ui.du(4.0)
                                        horizontalAlignment: HorizontalAlignment.Center
                                        verticalAlignment: VerticalAlignment.Center
                                    }
                                }

                                Container {
                                    verticalAlignment: VerticalAlignment.Center
                                    preferredWidth: ui.du(5.4)
                                    preferredHeight: ui.du(5.4)
                                    layout: DockLayout {
                                    }
                                    gestureHandlers: [
                                        TapHandler {
                                            onTapped: {
                                                callRow.ListItem.view.startCall(ListItemData.thread_id, ListItemData.thread_name, ListItemData.encrypted, "video");
                                            }
                                        }
                                    ]
                                    ImageView {
                                        imageSource: "asset:///icons/ic_video_call.png"
                                        filterColor: Color.create("#0084FF")
                                        loadEffect: ImageViewLoadEffect.None
                                        preferredWidth: ui.du(4.0)
                                        preferredHeight: ui.du(4.0)
                                        horizontalAlignment: HorizontalAlignment.Center
                                        verticalAlignment: VerticalAlignment.Center
                                    }
                                }
                            }

                            Container {
                                horizontalAlignment: HorizontalAlignment.Fill
                                preferredHeight: ui.px(1)
                                background: Color.create(backend.dividerColor)
                            }
                        }
                    }
                ]
            }
        }
    }

    attachedObjects: [
        ArrayDataModel {
            id: callsModel
        }
    ]
}
