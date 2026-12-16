import bb.cascades 1.4

Sheet {
    id: callSheet
    property bool swapVideos: false
    property bool proximityNear: false
    property variant proxSensor: null

    function updateProximity() {
        var need = (backend.callState == "connected" && !backend.callSpeaker && backend.callType != "video" && !backend.callMinimized);
        if (!need) {
            callSheet.proximityNear = false;
        }
        if (callSheet.proxSensor) {
            try {
                callSheet.proxSensor.active = need;
            } catch (e) {
            }
        }
    }

    onCreationCompleted: {
        backend.callChanged.connect(callSheet.checkClose);
        try {
            callSheet.proxSensor = Qt.createQmlObject('import QtMobility.sensors 1.2; ProximitySensor { active: false }', callSheet, "prox");
            callSheet.proxSensor.readingChanged.connect(function() {
                try {
                    callSheet.proximityNear = callSheet.proxSensor.reading.close ? true : false;
                } catch (e) {
                }
            });
        } catch (e) {
            callSheet.proxSensor = null;
        }
        callSheet.updateProximity();
    }

    function checkClose() {
        if (typeof backend === "undefined" || !backend) {
            return;
        }
        if (!backend.callCameraEnabled) {
            callSheet.swapVideos = false;
        }
        callSheet.updateProximity();
        if (!backend.callActive || backend.callMinimized) {
            callSheet.swapVideos = false;
            callSheet.close();
        }
    }

    function callerInitial() {
        var n = backend.callCallerName;
        if (n && n.length > 0) {
            return n.substring(0, 1).toUpperCase();
        }
        return "?";
    }

    onClosed: {
        if (callSheet.proxSensor) {
            try {
                callSheet.proxSensor.active = false;
            } catch (e) {
            }
        }
        if (typeof backend !== "undefined" && backend) {
            backend.callChanged.disconnect(callSheet.checkClose);
        }
        callSheet.destroy();
    }

    Page {
        Container {
            horizontalAlignment: HorizontalAlignment.Fill
            verticalAlignment: VerticalAlignment.Fill
            background: Color.create(backend.pageBg)
            layout: DockLayout {
            }

            // Full-bleed primary video layer (remote by default, or local when ringing/swapped)
            ImageView {
                visible: backend.callType == "video" && ((backend.hasLocalVideo && backend.callCameraEnabled && (callSheet.swapVideos || !backend.hasRemoteVideo)) || (!callSheet.swapVideos && backend.hasRemoteVideo))
                image: (backend.hasLocalVideo && backend.callCameraEnabled && (callSheet.swapVideos || !backend.hasRemoteVideo)) ? backend.localVideoImage : backend.remoteVideoImage
                loadEffect: ImageViewLoadEffect.None
                scalingMethod: ScalingMethod.AspectFit
                horizontalAlignment: HorizontalAlignment.Fill
                verticalAlignment: VerticalAlignment.Fill
            }

            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                verticalAlignment: VerticalAlignment.Fill
                leftPadding: ui.du(2.5)
                rightPadding: ui.du(2.5)
                topPadding: ui.du(2.0)
                bottomPadding: ui.du(3.0)
                layout: DockLayout {
                }

            // Top row: E2EE lock + Messenger badge + circular Minimize button
            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                verticalAlignment: VerticalAlignment.Top
                layout: StackLayout {
                    orientation: LayoutOrientation.LeftToRight
                }

                ImageView {
                    visible: backend.callType != "video"
                    imageSource: "asset:///icons/ic_lock.png"
                    filterColor: Color.create(backend.secondaryText)
                    loadEffect: ImageViewLoadEffect.None
                    preferredWidth: ui.du(2.6)
                    preferredHeight: ui.du(2.6)
                    verticalAlignment: VerticalAlignment.Center
                }

                Label {
                    visible: backend.callType != "video"
                    leftMargin: ui.du(0.8)
                    text: backend.i18n.messengerVoice
                    verticalAlignment: VerticalAlignment.Center
                    layoutProperties: StackLayoutProperties {
                        spaceQuota: 1
                    }
                    textStyle {
                        fontSize: FontSize.Small
                        color: Color.create(backend.secondaryText)
                    }
                }

                Container {
                    visible: backend.callType == "video" && (backend.hasRemoteVideo || callSheet.swapVideos)
                    verticalAlignment: VerticalAlignment.Center
                    layout: DockLayout {
                    }

                    ImageView {
                        imageSource: "asset:///icons/bubble.amd"
                        filterColor: Color.create("#AA111216")
                        loadEffect: ImageViewLoadEffect.None
                        horizontalAlignment: HorizontalAlignment.Fill
                        verticalAlignment: VerticalAlignment.Fill
                    }

                    Container {
                        leftPadding: ui.du(1.4)
                        rightPadding: ui.du(1.4)
                        topPadding: ui.du(0.8)
                        bottomPadding: ui.du(0.8)
                        layout: StackLayout {
                            orientation: LayoutOrientation.LeftToRight
                        }

                        ImageView {
                            visible: backend.callState == "connected"
                            imageSource: "asset:///icons/circle.png"
                            filterColor: Color.create("#22C55E")
                            loadEffect: ImageViewLoadEffect.None
                            preferredWidth: ui.du(1.4)
                            preferredHeight: ui.du(1.4)
                            verticalAlignment: VerticalAlignment.Center
                            rightMargin: ui.du(0.8)
                        }

                        Label {
                            verticalAlignment: VerticalAlignment.Center
                            topMargin: 0
                            bottomMargin: 0
                            text: backend.callState == "connected" ? (backend.callDurationText.length > 0 ? backend.callDurationText : "00:00") :
                                  backend.callState == "ringing" ? backend.i18n.incomingVideo :
                                  backend.callState == "calling" ? backend.i18n.calling :
                                  backend.callState == "ringing_out" ? backend.i18n.ringing :
                                  backend.i18n.connectingCallEllipsis
                            textStyle {
                                fontSize: FontSize.Small
                                fontWeight: FontWeight.Bold
                                color: Color.White
                            }
                        }
                    }
                }

                Container {
                    visible: backend.callType == "video"
                    layoutProperties: StackLayoutProperties {
                        spaceQuota: 1
                    }
                }

                Container {
                    preferredWidth: ui.du(7.0)
                    preferredHeight: ui.du(7.0)
                    verticalAlignment: VerticalAlignment.Center
                    layout: DockLayout {
                    }
                    gestureHandlers: [
                        TapHandler {
                            onTapped: {
                                backend.setCallMinimized(true);
                                callSheet.close();
                            }
                        }
                    ]

                    ImageView {
                        imageSource: "asset:///icons/circle.png"
                        filterColor: Color.create(backend.surfaceBg)
                        loadEffect: ImageViewLoadEffect.None
                        horizontalAlignment: HorizontalAlignment.Fill
                        verticalAlignment: VerticalAlignment.Fill
                    }

                    ImageView {
                        imageSource: "asset:///icons/ic_minimize.png"
                        filterColor: Color.create(backend.primaryText)
                        loadEffect: ImageViewLoadEffect.None
                        preferredWidth: ui.du(4.2)
                        preferredHeight: ui.du(4.2)
                        horizontalAlignment: HorizontalAlignment.Center
                        verticalAlignment: VerticalAlignment.Center
                    }
                }
            }

            // Enlarged PiP window (tap image to swap local/remote, tap button to switch front/rear)
            Container {
                visible: backend.callType == "video" && backend.hasRemoteVideo && ((!callSheet.swapVideos && backend.hasLocalVideo && backend.callCameraEnabled) || callSheet.swapVideos)
                horizontalAlignment: HorizontalAlignment.Right
                verticalAlignment: VerticalAlignment.Top
                topMargin: ui.du(9.0)
                preferredWidth: ui.du(22)
                preferredHeight: ui.du(29)
                background: Color.Black
                leftPadding: ui.px(2)
                rightPadding: ui.px(2)
                topPadding: ui.px(2)
                bottomPadding: ui.px(2)
                layout: DockLayout {
                }

                ImageView {
                    image: callSheet.swapVideos ? backend.remoteVideoImage : backend.localVideoImage
                    loadEffect: ImageViewLoadEffect.None
                    scalingMethod: ScalingMethod.AspectFit
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                    gestureHandlers: [
                        TapHandler {
                            onTapped: {
                                if (backend.hasRemoteVideo && backend.hasLocalVideo && backend.callCameraEnabled) {
                                    callSheet.swapVideos = !callSheet.swapVideos;
                                }
                            }
                        }
                    ]
                }

                Container {
                    visible: !callSheet.swapVideos
                    horizontalAlignment: HorizontalAlignment.Right
                    verticalAlignment: VerticalAlignment.Bottom
                    rightMargin: ui.du(0.8)
                    bottomMargin: ui.du(0.8)
                    preferredWidth: ui.du(9.4)
                    preferredHeight: ui.du(9.4)
                    layout: DockLayout {
                    }
                    gestureHandlers: [
                        TapHandler {
                            onTapped: {
                                backend.switchCallCamera();
                            }
                        }
                    ]
                    ImageView {
                        imageSource: "asset:///icons/circle.png"
                        filterColor: Color.create("#AA111216")
                        loadEffect: ImageViewLoadEffect.None
                        horizontalAlignment: HorizontalAlignment.Fill
                        verticalAlignment: VerticalAlignment.Fill
                    }
                    ImageView {
                        imageSource: "asset:///icons/ic_switch_camera.png"
                        filterColor: Color.White
                        loadEffect: ImageViewLoadEffect.None
                        preferredWidth: ui.du(6.0)
                        preferredHeight: ui.du(6.0)
                        horizontalAlignment: HorizontalAlignment.Center
                        verticalAlignment: VerticalAlignment.Center
                    }
                }
            }

            // Flip camera button when local camera is full-screen (ringing or swapped)
            Container {
                visible: backend.callType == "video" && backend.callCameraEnabled && backend.hasLocalVideo && (callSheet.swapVideos || !backend.hasRemoteVideo)
                horizontalAlignment: HorizontalAlignment.Left
                verticalAlignment: VerticalAlignment.Top
                topMargin: ui.du(9.0)
                preferredWidth: ui.du(10.0)
                preferredHeight: ui.du(10.0)
                layout: DockLayout {
                }
                gestureHandlers: [
                    TapHandler {
                        onTapped: {
                            backend.switchCallCamera();
                        }
                    }
                ]
                ImageView {
                    imageSource: "asset:///icons/circle.png"
                    filterColor: Color.create("#AA111216")
                    loadEffect: ImageViewLoadEffect.None
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                }
                ImageView {
                    imageSource: "asset:///icons/ic_switch_camera.png"
                    filterColor: Color.White
                    loadEffect: ImageViewLoadEffect.None
                    preferredWidth: ui.du(6.4)
                    preferredHeight: ui.du(6.4)
                    horizontalAlignment: HorizontalAlignment.Center
                    verticalAlignment: VerticalAlignment.Center
                }
            }

            // Center: halo + caller circular avatar photo (or initial), name, live timer/status
            Container {
                visible: !(backend.callType == "video" && (backend.hasRemoteVideo || callSheet.swapVideos))
                horizontalAlignment: HorizontalAlignment.Center
                verticalAlignment: VerticalAlignment.Center
                bottomMargin: ui.du(4.0)
                layout: StackLayout {
                    orientation: LayoutOrientation.TopToBottom
                }

                Container {
                    horizontalAlignment: HorizontalAlignment.Center
                    preferredWidth: ui.du(26)
                    preferredHeight: ui.du(26)
                    layout: DockLayout {
                    }

                    ImageView {
                        imageSource: "asset:///icons/call_halo.png"
                        loadEffect: ImageViewLoadEffect.None
                        horizontalAlignment: HorizontalAlignment.Fill
                        verticalAlignment: VerticalAlignment.Fill
                    }

                    Container {
                        horizontalAlignment: HorizontalAlignment.Center
                        verticalAlignment: VerticalAlignment.Center
                        preferredWidth: ui.du(17)
                        preferredHeight: ui.du(17)
                        layout: DockLayout {
                        }

                        Container {
                            visible: backend.callCallerAvatarUrl.length == 0
                            horizontalAlignment: HorizontalAlignment.Fill
                            verticalAlignment: VerticalAlignment.Fill
                            layout: DockLayout {
                            }

                            ImageView {
                                imageSource: "asset:///icons/circle.png"
                                filterColor: backend.callState == "connected" ? Color.create("#188038") : Color.create("#0084FF")
                                loadEffect: ImageViewLoadEffect.None
                                horizontalAlignment: HorizontalAlignment.Fill
                                verticalAlignment: VerticalAlignment.Fill
                            }

                            Label {
                                horizontalAlignment: HorizontalAlignment.Center
                                verticalAlignment: VerticalAlignment.Center
                                text: callSheet.callerInitial()
                                textStyle {
                                    fontSize: FontSize.XXLarge
                                    fontWeight: FontWeight.Bold
                                    color: Color.White
                                }
                            }
                        }

                        ImageView {
                            visible: backend.callCallerAvatarUrl.length > 0
                            imageSource: backend.callCallerAvatarUrl
                            loadEffect: ImageViewLoadEffect.None
                            scalingMethod: ScalingMethod.AspectFill
                            horizontalAlignment: HorizontalAlignment.Fill
                            verticalAlignment: VerticalAlignment.Fill
                        }

                        ImageView {
                            imageSource: "asset:///icons/avatar_ring.png"
                            filterColor: Color.create(backend.lightMode ? "#D1D5DB" : "#2A2E39")
                            loadEffect: ImageViewLoadEffect.None
                            horizontalAlignment: HorizontalAlignment.Fill
                            verticalAlignment: VerticalAlignment.Fill
                        }
                    }
                }

                Label {
                    topMargin: ui.du(1.2)
                    horizontalAlignment: HorizontalAlignment.Center
                    text: backend.callCallerName
                    multiline: true
                    textStyle {
                        fontSize: FontSize.XLarge
                        fontWeight: FontWeight.Bold
                        textAlign: TextAlign.Center
                        color: Color.create(backend.primaryText)
                    }
                }

                Label {
                    topMargin: ui.du(0.6)
                    horizontalAlignment: HorizontalAlignment.Center
                    text: backend.callState == "ringing" ? (backend.callType == "video" ? backend.i18n.incomingVideo : backend.i18n.incomingVoice) :
                          backend.callState == "calling" ? backend.i18n.calling :
                          backend.callState == "ringing_out" ? backend.i18n.ringing :
                          backend.callState == "connecting" ? backend.i18n.connectingCallEllipsis :
                          (backend.i18n.inCallPrefix + (backend.callDurationText.length > 0 ? backend.callDurationText : "00:00"))
                    textStyle {
                        fontSize: FontSize.Medium
                        fontWeight: FontWeight.Bold
                        color: backend.callState == "connected" ? Color.create("#22C55E") : Color.create("#0084FF")
                    }
                }
            }

            // Bottom: Messenger/zola10 circular icon buttons
            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                verticalAlignment: VerticalAlignment.Bottom
                layout: StackLayout {
                    orientation: LayoutOrientation.TopToBottom
                }

                // Incoming call: Decline (red) & Answer (green)
                Container {
                    visible: backend.callState == "ringing"
                    horizontalAlignment: HorizontalAlignment.Fill
                    leftPadding: ui.du(3.0)
                    rightPadding: ui.du(3.0)
                    layout: StackLayout {
                        orientation: LayoutOrientation.LeftToRight
                    }

                    Container {
                        layoutProperties: StackLayoutProperties {
                            spaceQuota: 1
                        }
                        layout: StackLayout {
                            orientation: LayoutOrientation.TopToBottom
                        }
                        gestureHandlers: [
                            TapHandler {
                                onTapped: {
                                    backend.hangupCall();
                                }
                            }
                        ]
                        Container {
                            horizontalAlignment: HorizontalAlignment.Center
                            preferredWidth: ui.du(11.2)
                            preferredHeight: ui.du(11.2)
                            layout: DockLayout {
                            }
                            ImageView {
                                imageSource: "asset:///icons/circle.png"
                                filterColor: Color.create("#EF4444")
                                loadEffect: ImageViewLoadEffect.None
                                horizontalAlignment: HorizontalAlignment.Fill
                                verticalAlignment: VerticalAlignment.Fill
                            }
                            ImageView {
                                imageSource: "asset:///icons/ic_hangup.png"
                                filterColor: Color.White
                                loadEffect: ImageViewLoadEffect.None
                                preferredWidth: ui.du(5.4)
                                preferredHeight: ui.du(5.4)
                                horizontalAlignment: HorizontalAlignment.Center
                                verticalAlignment: VerticalAlignment.Center
                            }
                        }
                        Label {
                            topMargin: ui.du(0.8)
                            horizontalAlignment: HorizontalAlignment.Center
                            text: backend.i18n.decline
                            textStyle {
                                fontSize: FontSize.XSmall
                                color: Color.create(backend.secondaryText)
                            }
                        }
                    }

                    Container {
                        layoutProperties: StackLayoutProperties {
                            spaceQuota: 1
                        }
                        layout: StackLayout {
                            orientation: LayoutOrientation.TopToBottom
                        }
                        gestureHandlers: [
                            TapHandler {
                                onTapped: {
                                    backend.acceptCall();
                                }
                            }
                        ]
                        Container {
                            horizontalAlignment: HorizontalAlignment.Center
                            preferredWidth: ui.du(11.2)
                            preferredHeight: ui.du(11.2)
                            layout: DockLayout {
                            }
                            ImageView {
                                imageSource: "asset:///icons/circle.png"
                                filterColor: Color.create("#22C55E")
                                loadEffect: ImageViewLoadEffect.None
                                horizontalAlignment: HorizontalAlignment.Fill
                                verticalAlignment: VerticalAlignment.Fill
                            }
                            ImageView {
                                imageSource: "asset:///icons/ic_call.png"
                                filterColor: Color.White
                                loadEffect: ImageViewLoadEffect.None
                                preferredWidth: ui.du(5.4)
                                preferredHeight: ui.du(5.4)
                                horizontalAlignment: HorizontalAlignment.Center
                                verticalAlignment: VerticalAlignment.Center
                            }
                        }
                        Label {
                            topMargin: ui.du(0.8)
                            horizontalAlignment: HorizontalAlignment.Center
                            text: backend.i18n.answer
                            textStyle {
                                fontSize: FontSize.XSmall
                                color: Color.create(backend.secondaryText)
                            }
                        }
                    }
                }

                // Active / Outgoing call: Mute, Camera (video), Speaker, End
                Container {
                    visible: backend.callState != "ringing"
                    horizontalAlignment: HorizontalAlignment.Fill
                    leftPadding: ui.du(1.5)
                    rightPadding: ui.du(1.5)
                    layout: StackLayout {
                        orientation: LayoutOrientation.LeftToRight
                    }

                    Container {
                        verticalAlignment: VerticalAlignment.Center
                        opacity: backend.callState == "connected" ? 1.0 : 0.4
                        layoutProperties: StackLayoutProperties {
                            spaceQuota: 1
                        }
                        layout: StackLayout {
                            orientation: LayoutOrientation.TopToBottom
                        }
                        gestureHandlers: [
                            TapHandler {
                                onTapped: {
                                    if (backend.callState == "connected") {
                                        backend.toggleMute();
                                    }
                                }
                            }
                        ]
                        Container {
                            horizontalAlignment: HorizontalAlignment.Center
                            preferredWidth: backend.callType == "video" ? ui.du(9.6) : ui.du(10.2)
                            preferredHeight: backend.callType == "video" ? ui.du(9.6) : ui.du(10.2)
                            layout: DockLayout {
                            }
                            ImageView {
                                imageSource: "asset:///icons/circle.png"
                                filterColor: backend.callMuted ? Color.White : Color.create(backend.surfaceBg)
                                loadEffect: ImageViewLoadEffect.None
                                horizontalAlignment: HorizontalAlignment.Fill
                                verticalAlignment: VerticalAlignment.Fill
                            }
                            ImageView {
                                imageSource: backend.callMuted ? "asset:///icons/ic_mute.png" : "asset:///icons/ic_unmute.png"
                                filterColor: backend.callMuted ? Color.create("#111216") : Color.create(backend.primaryText)
                                loadEffect: ImageViewLoadEffect.None
                                preferredWidth: ui.du(4.8)
                                preferredHeight: ui.du(4.8)
                                horizontalAlignment: HorizontalAlignment.Center
                                verticalAlignment: VerticalAlignment.Center
                            }
                        }
                        Label {
                            topMargin: ui.du(0.8)
                            horizontalAlignment: HorizontalAlignment.Center
                            text: backend.callMuted ? backend.i18n.unmuteMic : backend.i18n.muteMic
                            textStyle {
                                fontSize: FontSize.XSmall
                                color: Color.create(backend.secondaryText)
                            }
                        }
                    }

                    Container {
                        verticalAlignment: VerticalAlignment.Center
                        opacity: backend.callState == "connected" ? 1.0 : 0.4
                        layoutProperties: StackLayoutProperties {
                            spaceQuota: 1
                        }
                        layout: StackLayout {
                            orientation: LayoutOrientation.TopToBottom
                        }
                        gestureHandlers: [
                            TapHandler {
                                onTapped: {
                                    if (backend.callState == "connected") {
                                        if (backend.callType == "video") {
                                            backend.toggleCamera();
                                        } else {
                                            backend.upgradeToVideoCall();
                                        }
                                    }
                                }
                            }
                        ]
                        Container {
                            horizontalAlignment: HorizontalAlignment.Center
                            preferredWidth: ui.du(9.6)
                            preferredHeight: ui.du(9.6)
                            layout: DockLayout {
                            }
                            ImageView {
                                imageSource: "asset:///icons/circle.png"
                                filterColor: (backend.callType == "video" && !backend.callCameraEnabled) ? Color.White : Color.create(backend.surfaceBg)
                                loadEffect: ImageViewLoadEffect.None
                                horizontalAlignment: HorizontalAlignment.Fill
                                verticalAlignment: VerticalAlignment.Fill
                            }
                            ImageView {
                                imageSource: (backend.callType == "video" && !backend.callCameraEnabled) ? "asset:///icons/ic_video_call_off.png" : "asset:///icons/ic_video_call.png"
                                filterColor: (backend.callType == "video" && !backend.callCameraEnabled) ? Color.create("#111216") : Color.create(backend.primaryText)
                                loadEffect: ImageViewLoadEffect.None
                                preferredWidth: ui.du(4.8)
                                preferredHeight: ui.du(4.8)
                                horizontalAlignment: HorizontalAlignment.Center
                                verticalAlignment: VerticalAlignment.Center
                            }
                        }
                        Label {
                            topMargin: ui.du(0.8)
                            horizontalAlignment: HorizontalAlignment.Center
                            text: (backend.callType == "video" && backend.callCameraEnabled) ? backend.i18n.cameraOff : backend.i18n.cameraOn
                            textStyle {
                                fontSize: FontSize.XSmall
                                color: Color.create(backend.secondaryText)
                            }
                        }
                    }

                    Container {
                        verticalAlignment: VerticalAlignment.Center
                        opacity: backend.callState == "connected" ? 1.0 : 0.4
                        layoutProperties: StackLayoutProperties {
                            spaceQuota: 1
                        }
                        layout: StackLayout {
                            orientation: LayoutOrientation.TopToBottom
                        }
                        gestureHandlers: [
                            TapHandler {
                                onTapped: {
                                    if (backend.callState == "connected") {
                                        backend.toggleSpeaker();
                                    }
                                }
                            }
                        ]
                        Container {
                            horizontalAlignment: HorizontalAlignment.Center
                            preferredWidth: backend.callType == "video" ? ui.du(9.6) : ui.du(10.2)
                            preferredHeight: backend.callType == "video" ? ui.du(9.6) : ui.du(10.2)
                            layout: DockLayout {
                            }
                            ImageView {
                                imageSource: "asset:///icons/circle.png"
                                filterColor: backend.callSpeaker ? Color.create("#0084FF") : Color.create(backend.surfaceBg)
                                loadEffect: ImageViewLoadEffect.None
                                horizontalAlignment: HorizontalAlignment.Fill
                                verticalAlignment: VerticalAlignment.Fill
                            }
                            ImageView {
                                imageSource: "asset:///icons/ic_speaker.png"
                                filterColor: backend.callSpeaker ? Color.White : Color.create(backend.primaryText)
                                loadEffect: ImageViewLoadEffect.None
                                preferredWidth: ui.du(4.8)
                                preferredHeight: ui.du(4.8)
                                horizontalAlignment: HorizontalAlignment.Center
                                verticalAlignment: VerticalAlignment.Center
                            }
                        }
                        Label {
                            topMargin: ui.du(0.8)
                            horizontalAlignment: HorizontalAlignment.Center
                            text: backend.callSpeaker ? backend.i18n.speakerOn : backend.i18n.earpiece
                            textStyle {
                                fontSize: FontSize.XSmall
                                color: Color.create(backend.secondaryText)
                            }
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
                        gestureHandlers: [
                            TapHandler {
                                onTapped: {
                                    backend.hangupCall();
                                }
                            }
                        ]
                        Container {
                            horizontalAlignment: HorizontalAlignment.Center
                            preferredWidth: backend.callType == "video" ? ui.du(10.4) : ui.du(11.2)
                            preferredHeight: backend.callType == "video" ? ui.du(10.4) : ui.du(11.2)
                            layout: DockLayout {
                            }
                            ImageView {
                                imageSource: "asset:///icons/circle.png"
                                filterColor: Color.create("#EF4444")
                                loadEffect: ImageViewLoadEffect.None
                                horizontalAlignment: HorizontalAlignment.Fill
                                verticalAlignment: VerticalAlignment.Fill
                            }
                            ImageView {
                                imageSource: "asset:///icons/ic_hangup.png"
                                filterColor: Color.White
                                loadEffect: ImageViewLoadEffect.None
                                preferredWidth: ui.du(5.4)
                                preferredHeight: ui.du(5.4)
                                horizontalAlignment: HorizontalAlignment.Center
                                verticalAlignment: VerticalAlignment.Center
                            }
                        }
                        Label {
                            topMargin: ui.du(0.8)
                            horizontalAlignment: HorizontalAlignment.Center
                            text: backend.i18n.endCall
                            textStyle {
                                fontSize: FontSize.XSmall
                                color: Color.create(backend.secondaryText)
                            }
                        }
                    }
                }
            }
            }

            Container {
                visible: callSheet.proximityNear && backend.callState == "connected" && !backend.callSpeaker && backend.callType != "video"
                horizontalAlignment: HorizontalAlignment.Fill
                verticalAlignment: VerticalAlignment.Fill
                background: Color.Black
            }
        }
    }
}
