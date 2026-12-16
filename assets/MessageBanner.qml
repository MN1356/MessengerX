import bb.cascades 1.4

Container {
    id: messageBannerRoot
    property bool replyOpen: false
    property bool popupVisible: backend.messagePopupVisible
    onPopupVisibleChanged: {
        if (!popupVisible) {
            replyOpen = false;
            popupReplyField.text = "";
        }
    }
    visible: backend.messagePopupVisible
    horizontalAlignment: HorizontalAlignment.Fill
    background: Color.create(backend.lightMode ? "#EFF6FF" : "#10243E")
    leftPadding: ui.du(1.6)
    rightPadding: ui.du(0.8)
    topPadding: ui.du(0.9)
    bottomPadding: ui.du(0.9)
    layout: StackLayout {
        orientation: LayoutOrientation.TopToBottom
    }

    Container {
        horizontalAlignment: HorizontalAlignment.Fill
        layout: StackLayout {
            orientation: LayoutOrientation.LeftToRight
        }

        Container {
            horizontalAlignment: HorizontalAlignment.Fill
            verticalAlignment: VerticalAlignment.Center
            layoutProperties: StackLayoutProperties {
                spaceQuota: 1
            }
            layout: StackLayout {
                orientation: LayoutOrientation.LeftToRight
            }
            gestureHandlers: [
                TapHandler {
                    onTapped: {
                        backend.openMessagePopup();
                    }
                }
            ]

            Container {
                preferredWidth: ui.du(0.5)
                preferredHeight: ui.du(4.2)
                verticalAlignment: VerticalAlignment.Center
                rightMargin: ui.du(1.2)
                background: Color.create("#0084FF")
            }

            ImageView {
                imageSource: "asset:///icons/logo.png"
                loadEffect: ImageViewLoadEffect.None
                preferredWidth: ui.du(3.4)
                preferredHeight: ui.du(3.4)
                verticalAlignment: VerticalAlignment.Center
                rightMargin: ui.du(1.2)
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
                    text: backend.messagePopupTitle
                    textStyle {
                        fontSize: FontSize.Small
                        fontWeight: FontWeight.Bold
                        color: Color.create(backend.primaryText)
                    }
                }

                Label {
                    text: backend.messagePopupBody
                    textStyle {
                        fontSize: FontSize.XSmall
                        color: Color.create(backend.secondaryText)
                    }
                }
            }
        }

        Container {
            visible: !messageBannerRoot.replyOpen && backend.messagePopupThreadId.length > 0
            verticalAlignment: VerticalAlignment.Center
            leftPadding: ui.du(1.0)
            rightPadding: ui.du(1.0)
            topPadding: ui.du(0.5)
            bottomPadding: ui.du(0.5)
            rightMargin: ui.du(0.4)
            background: Color.create(backend.lightMode ? "#DBEAFE" : "#1D3B64")
            gestureHandlers: [
                TapHandler {
                    onTapped: {
                        messageBannerRoot.replyOpen = true;
                        backend.pauseMessagePopupTimer();
                        popupReplyField.requestFocus();
                    }
                }
            ]
            Label {
                text: backend.i18n.replyLabel
                textStyle {
                    fontSize: FontSize.XSmall
                    fontWeight: FontWeight.Bold
                    color: Color.create("#0084FF")
                }
            }
        }

        Container {
            verticalAlignment: VerticalAlignment.Center
            leftPadding: ui.du(1.4)
            rightPadding: ui.du(1.2)
            topPadding: ui.du(0.6)
            bottomPadding: ui.du(0.6)
            gestureHandlers: [
                TapHandler {
                    onTapped: {
                        messageBannerRoot.replyOpen = false;
                        popupReplyField.text = "";
                        backend.dismissMessagePopup();
                    }
                }
            ]

            Label {
                text: "\u00D7"
                textStyle {
                    fontSize: FontSize.Medium
                    fontWeight: FontWeight.Bold
                    color: Color.create(backend.secondaryText)
                }
            }
        }
    }

    Container {
        visible: messageBannerRoot.replyOpen
        horizontalAlignment: HorizontalAlignment.Fill
        topPadding: ui.du(0.8)
        layout: StackLayout {
            orientation: LayoutOrientation.LeftToRight
        }
        TextField {
            id: popupReplyField
            hintText: backend.i18n.messageHint
            inputMode: TextFieldInputMode.Chat
            layoutProperties: StackLayoutProperties {
                spaceQuota: 1
            }
            input {
                submitKey: SubmitKey.Send
                onSubmitted: {
                    var msg = popupReplyField.text.trim();
                    if (msg.length > 0) {
                        backend.sendQuickReply(backend.messagePopupThreadId, msg);
                        popupReplyField.text = "";
                        messageBannerRoot.replyOpen = false;
                    }
                }
            }
        }
        Button {
            leftMargin: ui.du(0.8)
            text: backend.i18n.send
            appearance: ControlAppearance.Primary
            focusPolicy: FocusPolicy.None
            onClicked: {
                var msg = popupReplyField.text.trim();
                if (msg.length > 0) {
                    backend.sendQuickReply(backend.messagePopupThreadId, msg);
                    popupReplyField.text = "";
                    messageBannerRoot.replyOpen = false;
                }
            }
        }
    }
}
