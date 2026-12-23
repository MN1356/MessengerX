import bb.cascades 1.4

Sheet {
    id: pinSheet

    onCreationCompleted: {
        backend.pinSucceeded.connect(pinSheet.onPinDone);
        e2eePinOtp.focusInput();
    }

    function onPinDone() {
        pinSheet.close();
    }

    onClosed: {
        backend.pinSucceeded.disconnect(pinSheet.onPinDone);
        pinSheet.destroy();
    }

    Page {
        titleBar: TitleBar {
            title: backend.i18n.pinTitle
            dismissAction: ActionItem {
                title: backend.i18n.cancel
                onTriggered: {
                    pinSheet.close();
                }
            }
            acceptAction: ActionItem {
                title: backend.i18n.unlockBtn
                enabled: !backend.pinBusy && e2eePinOtp.value.length == 6
                onTriggered: {
                    backend.restoreHistoryPin(e2eePinOtp.value);
                }
            }
        }

        Container {
            horizontalAlignment: HorizontalAlignment.Fill
            verticalAlignment: VerticalAlignment.Fill
            background: Color.create(backend.pageBg)

            ScrollView {
                scrollRole: ScrollRole.Main
                scrollViewProperties.scrollMode: ScrollMode.Vertical
                horizontalAlignment: HorizontalAlignment.Fill
                verticalAlignment: VerticalAlignment.Fill

                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    background: Color.create(backend.pageBg)
                    leftPadding: ui.du(2.5)
                    rightPadding: ui.du(2.5)
                    topPadding: ui.du(2)
                    bottomPadding: ui.du(2.5)
                    layout: StackLayout {
                        orientation: LayoutOrientation.TopToBottom
                    }

                    Label {
                        text: backend.i18n.pinDesc
                        multiline: true
                        textStyle {
                            fontSize: FontSize.Small
                            color: Color.create(backend.secondaryText)
                        }
                    }

                    PinOtpInput {
                        id: e2eePinOtp
                        topMargin: ui.du(2.0)
                        inputEnabled: !backend.pinBusy
                        onSubmitted: {
                            if (!backend.pinBusy) {
                                backend.restoreHistoryPin(pin);
                            }
                        }
                    }

                    Container {
                        visible: backend.pinError.length > 0
                        horizontalAlignment: HorizontalAlignment.Fill
                        topMargin: ui.du(1.6)
                        leftPadding: ui.du(1.5)
                        rightPadding: ui.du(1.5)
                        topPadding: ui.du(1)
                        bottomPadding: ui.du(1)
                        background: Color.create(backend.lightMode ? "#FEE2E2" : "#3D1515")
                        Label {
                            text: backend.pinError
                            multiline: true
                            textStyle {
                                fontSize: FontSize.Small
                                color: Color.create(backend.lightMode ? "#B91C1C" : "#FF9E9E")
                            }
                        }
                    }

                    Container {
                        topPadding: ui.du(2)
                        horizontalAlignment: HorizontalAlignment.Fill
                        Button {
                            horizontalAlignment: HorizontalAlignment.Fill
                            appearance: ControlAppearance.Primary
                            text: backend.i18n.unlockBtn
                            enabled: !backend.pinBusy && e2eePinOtp.value.length == 6
                            onClicked: {
                                backend.restoreHistoryPin(e2eePinOtp.value);
                            }
                        }
                    }

                    Container {
                        topPadding: ui.du(1.6)
                        horizontalAlignment: HorizontalAlignment.Center
                        ActivityIndicator {
                            running: backend.pinBusy
                            preferredWidth: ui.du(5)
                            preferredHeight: ui.du(5)
                        }
                    }
                }
            }
        }
    }
}
