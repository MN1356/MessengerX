import bb.cascades 1.4

Container {
    visible: backend.callActive && (backend.callMinimized || !backend.callSheetOpen)
    horizontalAlignment: HorizontalAlignment.Fill
    background: backend.callState == "connected" ? Color.create("#188038") : Color.create("#0B5ED7")
    leftPadding: ui.du(2.0)
    rightPadding: ui.du(2.0)
    topPadding: ui.du(1.0)
    bottomPadding: ui.du(1.0)
    layout: StackLayout {
        orientation: LayoutOrientation.LeftToRight
    }
    gestureHandlers: [
        TapHandler {
            onTapped: {
                backend.setCallMinimized(false);
            }
        }
    ]

    ImageView {
        imageSource: "asset:///icons/ic_call.png"
        filterColor: Color.White
        loadEffect: ImageViewLoadEffect.None
        preferredWidth: ui.du(3.6)
        preferredHeight: ui.du(3.6)
        verticalAlignment: VerticalAlignment.Center
        rightMargin: ui.du(1.0)
    }

    Label {
        verticalAlignment: VerticalAlignment.Center
        layoutProperties: StackLayoutProperties {
            spaceQuota: 1
        }
        text: backend.callCallerName + " · " + (
            backend.callDurationText.length > 0 ? backend.callDurationText : (
            backend.callState == "ringing" ? backend.i18n.incomingShort :
            backend.callState == "calling" ? backend.i18n.calling :
            backend.callState == "ringing_out" ? backend.i18n.ringing : backend.i18n.connectingCallEllipsis)
        )
        textStyle {
            fontSize: FontSize.Small
            fontWeight: FontWeight.Bold
            color: Color.White
        }
    }

    Label {
        verticalAlignment: VerticalAlignment.Center
        leftMargin: ui.du(1.0)
        text: backend.i18n.tapToReturnCall
        textStyle {
            fontSize: FontSize.XXSmall
            color: Color.create("#E5F2FF")
        }
    }
}
