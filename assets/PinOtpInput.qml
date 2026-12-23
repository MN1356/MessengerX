import bb.cascades 1.4

Container {
    id: otpRoot
    property string value: ""
    property bool inputEnabled: true
    property bool autoSubmit: true
    signal submitted(string pin)

    horizontalAlignment: HorizontalAlignment.Fill
    layout: DockLayout {
    }

    function clear() {
        hiddenField.text = "";
        otpRoot.value = "";
    }

    function focusInput() {
        if (otpRoot.inputEnabled) {
            hiddenField.requestFocus();
        }
    }

    // Hidden native BB10 T9 numeric keyboard driver
    TextField {
        id: hiddenField
        horizontalAlignment: HorizontalAlignment.Fill
        verticalAlignment: VerticalAlignment.Center
        opacity: 0.01
        enabled: otpRoot.inputEnabled
        inputMode: TextFieldInputMode.NumericPassword
        maximumLength: 6
        onTextChanging: {
            var d = text.replace(/[^0-9]/g, "");
            if (d.length > 6) {
                d = d.slice(0, 6);
            }
            if (d !== text) {
                hiddenField.text = d;
            }
            if (otpRoot.value !== d) {
                otpRoot.value = d;
                if (otpRoot.autoSubmit && d.length === 6) {
                    otpRoot.submitted(d);
                }
            }
        }
        input {
            flags: TextInputFlag.AutoCorrectionOff | TextInputFlag.SpellCheckOff | TextInputFlag.PredictionOff
            submitKey: SubmitKey.Done
            onSubmitted: {
                if (otpRoot.value.length === 6) {
                    otpRoot.submitted(otpRoot.value);
                }
            }
        }
    }

    // 6 OTP digit boxes
    Container {
        horizontalAlignment: HorizontalAlignment.Center
        verticalAlignment: VerticalAlignment.Center
        layout: StackLayout {
            orientation: LayoutOrientation.LeftToRight
        }
        gestureHandlers: [
            TapHandler {
                onTapped: {
                    if (otpRoot.inputEnabled) {
                        hiddenField.requestFocus();
                    }
                }
            }
        ]

        // Box 0
        Container {
            preferredWidth: ui.du(8.0)
            preferredHeight: ui.du(8.8)
            rightMargin: ui.du(1.1)
            leftPadding: ui.px(3)
            rightPadding: ui.px(3)
            topPadding: ui.px(3)
            bottomPadding: ui.px(3)
            background: Color.create(otpRoot.value.length === 0 ? "#0084FF" : (otpRoot.value.length > 0 ? (backend.lightMode ? "#93C5FD" : "#1D4ED8") : backend.dividerColor))
            layout: DockLayout {}
            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                verticalAlignment: VerticalAlignment.Fill
                background: Color.create(backend.lightMode ? "#F9FAFB" : "#111827")
                layout: DockLayout {}
                ImageView {
                    visible: otpRoot.value.length > 0
                    imageSource: "asset:///icons/circle.png"
                    filterColor: Color.create(backend.primaryText)
                    loadEffect: ImageViewLoadEffect.None
                    preferredWidth: ui.du(2.2)
                    preferredHeight: ui.du(2.2)
                    horizontalAlignment: HorizontalAlignment.Center
                    verticalAlignment: VerticalAlignment.Center
                }
            }
        }

        // Box 1
        Container {
            preferredWidth: ui.du(8.0)
            preferredHeight: ui.du(8.8)
            rightMargin: ui.du(1.1)
            leftPadding: ui.px(3)
            rightPadding: ui.px(3)
            topPadding: ui.px(3)
            bottomPadding: ui.px(3)
            background: Color.create(otpRoot.value.length === 1 ? "#0084FF" : (otpRoot.value.length > 1 ? (backend.lightMode ? "#93C5FD" : "#1D4ED8") : backend.dividerColor))
            layout: DockLayout {}
            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                verticalAlignment: VerticalAlignment.Fill
                background: Color.create(backend.lightMode ? "#F9FAFB" : "#111827")
                layout: DockLayout {}
                ImageView {
                    visible: otpRoot.value.length > 1
                    imageSource: "asset:///icons/circle.png"
                    filterColor: Color.create(backend.primaryText)
                    loadEffect: ImageViewLoadEffect.None
                    preferredWidth: ui.du(2.2)
                    preferredHeight: ui.du(2.2)
                    horizontalAlignment: HorizontalAlignment.Center
                    verticalAlignment: VerticalAlignment.Center
                }
            }
        }

        // Box 2
        Container {
            preferredWidth: ui.du(8.0)
            preferredHeight: ui.du(8.8)
            rightMargin: ui.du(1.1)
            leftPadding: ui.px(3)
            rightPadding: ui.px(3)
            topPadding: ui.px(3)
            bottomPadding: ui.px(3)
            background: Color.create(otpRoot.value.length === 2 ? "#0084FF" : (otpRoot.value.length > 2 ? (backend.lightMode ? "#93C5FD" : "#1D4ED8") : backend.dividerColor))
            layout: DockLayout {}
            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                verticalAlignment: VerticalAlignment.Fill
                background: Color.create(backend.lightMode ? "#F9FAFB" : "#111827")
                layout: DockLayout {}
                ImageView {
                    visible: otpRoot.value.length > 2
                    imageSource: "asset:///icons/circle.png"
                    filterColor: Color.create(backend.primaryText)
                    loadEffect: ImageViewLoadEffect.None
                    preferredWidth: ui.du(2.2)
                    preferredHeight: ui.du(2.2)
                    horizontalAlignment: HorizontalAlignment.Center
                    verticalAlignment: VerticalAlignment.Center
                }
            }
        }

        // Box 3
        Container {
            preferredWidth: ui.du(8.0)
            preferredHeight: ui.du(8.8)
            rightMargin: ui.du(1.1)
            leftPadding: ui.px(3)
            rightPadding: ui.px(3)
            topPadding: ui.px(3)
            bottomPadding: ui.px(3)
            background: Color.create(otpRoot.value.length === 3 ? "#0084FF" : (otpRoot.value.length > 3 ? (backend.lightMode ? "#93C5FD" : "#1D4ED8") : backend.dividerColor))
            layout: DockLayout {}
            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                verticalAlignment: VerticalAlignment.Fill
                background: Color.create(backend.lightMode ? "#F9FAFB" : "#111827")
                layout: DockLayout {}
                ImageView {
                    visible: otpRoot.value.length > 3
                    imageSource: "asset:///icons/circle.png"
                    filterColor: Color.create(backend.primaryText)
                    loadEffect: ImageViewLoadEffect.None
                    preferredWidth: ui.du(2.2)
                    preferredHeight: ui.du(2.2)
                    horizontalAlignment: HorizontalAlignment.Center
                    verticalAlignment: VerticalAlignment.Center
                }
            }
        }

        // Box 4
        Container {
            preferredWidth: ui.du(8.0)
            preferredHeight: ui.du(8.8)
            rightMargin: ui.du(1.1)
            leftPadding: ui.px(3)
            rightPadding: ui.px(3)
            topPadding: ui.px(3)
            bottomPadding: ui.px(3)
            background: Color.create(otpRoot.value.length === 4 ? "#0084FF" : (otpRoot.value.length > 4 ? (backend.lightMode ? "#93C5FD" : "#1D4ED8") : backend.dividerColor))
            layout: DockLayout {}
            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                verticalAlignment: VerticalAlignment.Fill
                background: Color.create(backend.lightMode ? "#F9FAFB" : "#111827")
                layout: DockLayout {}
                ImageView {
                    visible: otpRoot.value.length > 4
                    imageSource: "asset:///icons/circle.png"
                    filterColor: Color.create(backend.primaryText)
                    loadEffect: ImageViewLoadEffect.None
                    preferredWidth: ui.du(2.2)
                    preferredHeight: ui.du(2.2)
                    horizontalAlignment: HorizontalAlignment.Center
                    verticalAlignment: VerticalAlignment.Center
                }
            }
        }

        // Box 5
        Container {
            preferredWidth: ui.du(8.0)
            preferredHeight: ui.du(8.8)
            leftPadding: ui.px(3)
            rightPadding: ui.px(3)
            topPadding: ui.px(3)
            bottomPadding: ui.px(3)
            background: Color.create(otpRoot.value.length === 5 ? "#0084FF" : (otpRoot.value.length > 5 ? (backend.lightMode ? "#93C5FD" : "#1D4ED8") : backend.dividerColor))
            layout: DockLayout {}
            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                verticalAlignment: VerticalAlignment.Fill
                background: Color.create(backend.lightMode ? "#F9FAFB" : "#111827")
                layout: DockLayout {}
                ImageView {
                    visible: otpRoot.value.length > 5
                    imageSource: "asset:///icons/circle.png"
                    filterColor: Color.create(backend.primaryText)
                    loadEffect: ImageViewLoadEffect.None
                    preferredWidth: ui.du(2.2)
                    preferredHeight: ui.du(2.2)
                    horizontalAlignment: HorizontalAlignment.Center
                    verticalAlignment: VerticalAlignment.Center
                }
            }
        }
    }
}
