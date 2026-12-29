import bb.cascades 1.4

Sheet {
    id: callSheet
    property bool swapVideos: false
    property bool proximityBlocked: backend.callProximityNear && backend.callState == "connected" && backend.callAudioRoute == "handset" && backend.callType != "video" && !backend.callMinimized

    onCreationCompleted: {
        backend.callChanged.connect(callSheet.checkClose);
        backend.setCallSheetOpen(true);
    }

    function checkClose() {
        if (typeof backend === "undefined" || !backend) {
            return;
        }
        if (!backend.callCameraEnabled || !backend.hasRemoteVideo) {
            callSheet.swapVideos = false;
        }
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
        if (typeof backend !== "undefined" && backend) {
            backend.setCallSheetOpen(false);
            backend.callChanged.disconnect(callSheet.checkClose);
        }
        callSheet.destroy();
    }

    Page {
        Container {
            horizontalAlignment: HorizontalAlignment.Fill
            verticalAlignment: VerticalAlignment.Fill
            background: callSheet.proximityBlocked ? Color.Black : Color.create("#090B0E")
            layout: DockLayout {
            }

            // Full-bleed primary video layer (remote when on; local only when swapped while remote is on)
            ImageView {
                visible: backend.callType == "video" && backend.hasRemoteVideo
                image: (callSheet.swapVideos && backend.hasLocalVideo && backend.callCameraEnabled) ? backend.localVideoImage : backend.remoteVideoImage
                loadEffect: ImageViewLoadEffect.None
                scalingMethod: ScalingMethod.AspectFit
                horizontalAlignment: HorizontalAlignment.Fill
                verticalAlignment: VerticalAlignment.Fill
            }

            // BBM Meetings overlay layer
            Container {
                visible: !callSheet.proximityBlocked
                horizontalAlignment: HorizontalAlignment.Fill
                verticalAlignment: VerticalAlignment.Fill
                layout: DockLayout {
                }

                // Voice / Video-off Hero Stage (centered slightly above middle)
                Container {
                    visible: !(backend.callType == "video" && backend.hasRemoteVideo)
                    horizontalAlignment: HorizontalAlignment.Center
                    verticalAlignment: VerticalAlignment.Center
                    bottomMargin: ui.du(6.0)
                    layout: StackLayout {
                        orientation: LayoutOrientation.TopToBottom
                    }

                    Container {
                        horizontalAlignment: HorizontalAlignment.Center
                        preferredWidth: ui.du(25)
                        preferredHeight: ui.du(25)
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
                            preferredWidth: ui.du(18.5)
                            preferredHeight: ui.du(18.5)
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
                                    filterColor: backend.callState == "connected" ? Color.create("#0098DB") : Color.create("#1E293B")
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
                                filterColor: Color.create("#0098DB")
                                loadEffect: ImageViewLoadEffect.None
                                horizontalAlignment: HorizontalAlignment.Fill
                                verticalAlignment: VerticalAlignment.Fill
                            }
                        }
                    }

                    Label {
                        topMargin: ui.du(1.6)
                        horizontalAlignment: HorizontalAlignment.Center
                        text: backend.callCallerName
                        multiline: true
                        textStyle {
                            fontSize: FontSize.XLarge
                            fontWeight: FontWeight.Bold
                            textAlign: TextAlign.Center
                            color: Color.White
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
                            color: backend.callState == "connected" ? Color.create("#22C55E") : Color.create("#0098DB")
                        }
                    }
                }

                // Top translucent overlay bar (BBM Meetings header + isolated End Call pill)
                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Top
                    preferredHeight: ui.du(11.5)
                    background: Color.create("#BA0D1015")
                    leftPadding: ui.du(2.0)
                    rightPadding: ui.du(1.8)
                    topPadding: ui.du(1.4)
                    bottomPadding: ui.du(1.4)
                    layout: StackLayout {
                        orientation: LayoutOrientation.LeftToRight
                    }

                    // Status / caller + timer on left
                    Container {
                        verticalAlignment: VerticalAlignment.Center
                        layoutProperties: StackLayoutProperties {
                            spaceQuota: 1
                        }
                        layout: StackLayout {
                            orientation: LayoutOrientation.LeftToRight
                        }

                        ImageView {
                            visible: backend.callState == "connected"
                            imageSource: "asset:///icons/circle.png"
                            filterColor: Color.create("#22C55E")
                            loadEffect: ImageViewLoadEffect.None
                            preferredWidth: ui.du(1.3)
                            preferredHeight: ui.du(1.3)
                            verticalAlignment: VerticalAlignment.Center
                            rightMargin: ui.du(1.0)
                        }

                        ImageView {
                            visible: backend.callState != "connected"
                            imageSource: "asset:///icons/ic_lock.png"
                            filterColor: Color.create("#94A3B8")
                            loadEffect: ImageViewLoadEffect.None
                            preferredWidth: ui.du(2.2)
                            preferredHeight: ui.du(2.2)
                            verticalAlignment: VerticalAlignment.Center
                            rightMargin: ui.du(0.8)
                        }

                        Label {
                            verticalAlignment: VerticalAlignment.Center
                            topMargin: 0
                            bottomMargin: 0
                            layoutProperties: StackLayoutProperties {
                                spaceQuota: 1
                            }
                            text: backend.callState == "connected" ?
                                  (backend.callCallerName + " · " + (backend.callDurationText.length > 0 ? backend.callDurationText : "00:00")) :
                                  backend.callState == "ringing" ? (backend.callType == "video" ? backend.i18n.incomingVideo : backend.i18n.messengerVoice) :
                                  backend.callState == "calling" ? backend.i18n.calling :
                                  backend.callState == "ringing_out" ? backend.i18n.ringing :
                                  backend.i18n.connectingCallEllipsis
                            textStyle {
                                fontSize: FontSize.Small
                                fontWeight: backend.callState == "connected" ? FontWeight.Bold : FontWeight.Normal
                                color: backend.callState == "connected" ? Color.White : Color.create("#E2E8F0")
                            }
                        }
                    }

                    // Isolated End Call red pill (active/outgoing)
                    Container {
                        visible: backend.callState != "ringing"
                        preferredWidth: ui.du(16.5)
                        preferredHeight: ui.du(6.4)
                        verticalAlignment: VerticalAlignment.Center
                        leftMargin: ui.du(1.2)
                        navigation.focusPolicy: backend.isPassport ? NavigationFocusPolicy.NotFocusable : NavigationFocusPolicy.Focusable
                        layout: DockLayout {
                        }
                        gestureHandlers: [
                            TapHandler {
                                onTapped: {
                                    backend.hangupCall();
                                }
                            }
                        ]

                        ImageView {
                            imageSource: "asset:///icons/bubble.amd"
                            filterColor: Color.create("#E52D27")
                            loadEffect: ImageViewLoadEffect.None
                            horizontalAlignment: HorizontalAlignment.Fill
                            verticalAlignment: VerticalAlignment.Fill
                        }

                        ImageView {
                            imageSource: "asset:///icons/ic_hangup.png"
                            filterColor: Color.White
                            loadEffect: ImageViewLoadEffect.None
                            preferredWidth: ui.du(4.6)
                            preferredHeight: ui.du(4.6)
                            horizontalAlignment: HorizontalAlignment.Center
                            verticalAlignment: VerticalAlignment.Center
                        }
                    }

                    // Compact Minimize button (ringing)
                    Container {
                        visible: backend.callState == "ringing"
                        preferredWidth: ui.du(5.6)
                        preferredHeight: ui.du(5.6)
                        verticalAlignment: VerticalAlignment.Center
                        leftMargin: ui.du(1.2)
                        navigation.focusPolicy: backend.isPassport ? NavigationFocusPolicy.NotFocusable : NavigationFocusPolicy.Focusable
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
                            filterColor: Color.create("#33FFFFFF")
                            loadEffect: ImageViewLoadEffect.None
                            horizontalAlignment: HorizontalAlignment.Fill
                            verticalAlignment: VerticalAlignment.Fill
                        }

                        ImageView {
                            imageSource: "asset:///icons/ic_minimize.png"
                            filterColor: Color.White
                            loadEffect: ImageViewLoadEffect.None
                            preferredWidth: ui.du(3.2)
                            preferredHeight: ui.du(3.2)
                            horizontalAlignment: HorizontalAlignment.Center
                            verticalAlignment: VerticalAlignment.Center
                        }
                    }
                }

                // Bottom translucent control bar (BBM Meetings style)
                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Bottom
                    minHeight: ui.du(13.0)
                    background: Color.create("#CC0B0E13")
                    topPadding: ui.du(2.0)
                    bottomPadding: ui.du(2.0)
                    layout: StackLayout {
                        orientation: LayoutOrientation.TopToBottom
                    }

                    // Incoming call: Decline (red) & Answer (green) circular buttons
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
                            navigation.focusPolicy: backend.isPassport ? NavigationFocusPolicy.NotFocusable : NavigationFocusPolicy.Focusable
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
                                preferredWidth: ui.du(10.2)
                                preferredHeight: ui.du(10.2)
                                layout: DockLayout {
                                }
                                ImageView {
                                    imageSource: "asset:///icons/circle.png"
                                    filterColor: Color.create("#E52D27")
                                    loadEffect: ImageViewLoadEffect.None
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    verticalAlignment: VerticalAlignment.Fill
                                }
                                ImageView {
                                    imageSource: "asset:///icons/ic_hangup.png"
                                    filterColor: Color.White
                                    loadEffect: ImageViewLoadEffect.None
                                    preferredWidth: ui.du(4.8)
                                    preferredHeight: ui.du(4.8)
                                    horizontalAlignment: HorizontalAlignment.Center
                                    verticalAlignment: VerticalAlignment.Center
                                }
                            }
                            Label {
                                topMargin: ui.du(0.6)
                                horizontalAlignment: HorizontalAlignment.Center
                                text: backend.i18n.decline
                                textStyle {
                                    fontSize: FontSize.XSmall
                                    color: Color.create("#CBD5E1")
                                }
                            }
                        }

                        Container {
                            layoutProperties: StackLayoutProperties {
                                spaceQuota: 1
                            }
                            navigation.focusPolicy: backend.isPassport ? NavigationFocusPolicy.NotFocusable : NavigationFocusPolicy.Focusable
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
                                preferredWidth: ui.du(10.2)
                                preferredHeight: ui.du(10.2)
                                layout: DockLayout {
                                }
                                ImageView {
                                    imageSource: "asset:///icons/circle.png"
                                    filterColor: Color.create("#00A651")
                                    loadEffect: ImageViewLoadEffect.None
                                    horizontalAlignment: HorizontalAlignment.Fill
                                    verticalAlignment: VerticalAlignment.Fill
                                }
                                ImageView {
                                    imageSource: "asset:///icons/ic_call.png"
                                    filterColor: Color.White
                                    loadEffect: ImageViewLoadEffect.None
                                    preferredWidth: ui.du(4.8)
                                    preferredHeight: ui.du(4.8)
                                    horizontalAlignment: HorizontalAlignment.Center
                                    verticalAlignment: VerticalAlignment.Center
                                }
                            }
                            Label {
                                topMargin: ui.du(0.6)
                                horizontalAlignment: HorizontalAlignment.Center
                                text: backend.i18n.answer
                                textStyle {
                                    fontSize: FontSize.XSmall
                                    color: Color.create("#CBD5E1")
                                }
                            }
                        }
                    }

                    // Active / Outgoing: clean 4-slot BBM Meetings icon+label bar
                    Container {
                        visible: backend.callState != "ringing"
                        horizontalAlignment: HorizontalAlignment.Fill
                        leftPadding: ui.du(1.0)
                        rightPadding: ui.du(1.0)
                        layout: StackLayout {
                            orientation: LayoutOrientation.LeftToRight
                        }

                        // 1. Audio (Mic)
                        Container {
                            verticalAlignment: VerticalAlignment.Center
                            opacity: backend.callState == "connected" ? 1.0 : 0.4
                            navigation.focusPolicy: backend.isPassport ? NavigationFocusPolicy.NotFocusable : NavigationFocusPolicy.Focusable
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
                            ImageView {
                                horizontalAlignment: HorizontalAlignment.Center
                                imageSource: backend.callMuted ? "asset:///icons/ic_mute.png" : "asset:///icons/ic_unmute.png"
                                filterColor: backend.callMuted ? Color.create("#E52D27") : Color.White
                                loadEffect: ImageViewLoadEffect.None
                                preferredWidth: ui.du(5.2)
                                preferredHeight: ui.du(5.2)
                            }
                            Label {
                                topMargin: ui.du(0.5)
                                horizontalAlignment: HorizontalAlignment.Center
                                text: backend.callMuted ? backend.i18n.unmuteMic : backend.i18n.muteMic
                                textStyle {
                                    fontSize: FontSize.XSmall
                                    color: backend.callMuted ? Color.create("#FCA5A5") : Color.create("#CCCCCC")
                                }
                            }
                        }

                        // 2. Video (Camera)
                        Container {
                            verticalAlignment: VerticalAlignment.Center
                            opacity: backend.callState == "connected" ? 1.0 : 0.4
                            navigation.focusPolicy: backend.isPassport ? NavigationFocusPolicy.NotFocusable : NavigationFocusPolicy.Focusable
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
                            ImageView {
                                horizontalAlignment: HorizontalAlignment.Center
                                imageSource: (backend.callType == "video" && !backend.callCameraEnabled) ? "asset:///icons/ic_video_call_off.png" : "asset:///icons/ic_video_call.png"
                                filterColor: (backend.callType == "video" && !backend.callCameraEnabled) ? Color.create("#94A3B8") :
                                             (backend.callType == "video" && backend.callCameraEnabled) ? Color.create("#0098DB") : Color.White
                                loadEffect: ImageViewLoadEffect.None
                                preferredWidth: ui.du(5.2)
                                preferredHeight: ui.du(5.2)
                            }
                            Label {
                                topMargin: ui.du(0.5)
                                horizontalAlignment: HorizontalAlignment.Center
                                text: (backend.callType == "video" && backend.callCameraEnabled) ? backend.i18n.cameraOff : backend.i18n.cameraOn
                                textStyle {
                                    fontSize: FontSize.XSmall
                                    color: (backend.callType == "video" && backend.callCameraEnabled) ? Color.create("#7DD3FC") : Color.create("#CCCCCC")
                                }
                            }
                        }

                        // 3. Flip Camera (when video camera is active)
                        Container {
                            visible: backend.callType == "video" && backend.callCameraEnabled
                            verticalAlignment: VerticalAlignment.Center
                            navigation.focusPolicy: backend.isPassport ? NavigationFocusPolicy.NotFocusable : NavigationFocusPolicy.Focusable
                            layoutProperties: StackLayoutProperties {
                                spaceQuota: 1
                            }
                            layout: StackLayout {
                                orientation: LayoutOrientation.TopToBottom
                            }
                            gestureHandlers: [
                                TapHandler {
                                    onTapped: {
                                        backend.switchCallCamera();
                                    }
                                }
                            ]
                            ImageView {
                                horizontalAlignment: HorizontalAlignment.Center
                                imageSource: "asset:///icons/ic_switch_camera.png"
                                filterColor: Color.White
                                loadEffect: ImageViewLoadEffect.None
                                preferredWidth: ui.du(5.2)
                                preferredHeight: ui.du(5.2)
                            }
                            Label {
                                topMargin: ui.du(0.5)
                                horizontalAlignment: HorizontalAlignment.Center
                                text: backend.i18n.flipCamera
                                textStyle {
                                    fontSize: FontSize.XSmall
                                    color: Color.create("#CCCCCC")
                                }
                            }
                        }

                        // 4. Chat / Minimize
                        Container {
                            verticalAlignment: VerticalAlignment.Center
                            navigation.focusPolicy: backend.isPassport ? NavigationFocusPolicy.NotFocusable : NavigationFocusPolicy.Focusable
                            layoutProperties: StackLayoutProperties {
                                spaceQuota: 1
                            }
                            layout: StackLayout {
                                orientation: LayoutOrientation.TopToBottom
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
                                horizontalAlignment: HorizontalAlignment.Center
                                imageSource: "asset:///icons/ic_call_chat.png"
                                filterColor: Color.White
                                loadEffect: ImageViewLoadEffect.None
                                preferredWidth: ui.du(5.2)
                                preferredHeight: ui.du(5.2)
                            }
                            Label {
                                topMargin: ui.du(0.5)
                                horizontalAlignment: HorizontalAlignment.Center
                                text: backend.i18n.chats
                                textStyle {
                                    fontSize: FontSize.XSmall
                                    color: Color.create("#CCCCCC")
                                }
                            }
                        }
                    }
                }

                // Upper-left floating circular Speaker toggle (padding wrapper avoids DockLayout margin bug)
                Container {
                    visible: backend.callState != "ringing"
                    horizontalAlignment: HorizontalAlignment.Left
                    verticalAlignment: VerticalAlignment.Top
                    topPadding: ui.du(12.8)
                    leftPadding: ui.du(1.8)
                    opacity: backend.callState == "connected" ? 1.0 : 0.4

                    Container {
                        preferredWidth: ui.du(7.8)
                        preferredHeight: ui.du(7.8)
                        navigation.focusPolicy: backend.isPassport ? NavigationFocusPolicy.NotFocusable : NavigationFocusPolicy.Focusable
                        layout: DockLayout {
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

                        ImageView {
                            imageSource: "asset:///icons/circle.png"
                            filterColor: backend.callAudioRoute == "handset" ? Color.create("#CC1C222B") : Color.create("#0098DB")
                            loadEffect: ImageViewLoadEffect.None
                            horizontalAlignment: HorizontalAlignment.Fill
                            verticalAlignment: VerticalAlignment.Fill
                        }

                        ImageView {
                            imageSource: backend.callAudioRoute == "bluetooth" ? "asset:///icons/ic_bluetooth.png" :
                                         (backend.callAudioRoute == "headset" ? "asset:///icons/ic_headset.png" : "asset:///icons/ic_speaker.png")
                            filterColor: Color.White
                            loadEffect: ImageViewLoadEffect.None
                            preferredWidth: ui.du(4.2)
                            preferredHeight: ui.du(4.2)
                            horizontalAlignment: HorizontalAlignment.Center
                            verticalAlignment: VerticalAlignment.Center
                        }
                    }
                }

                // Top-right floating flip-camera button when local camera is full-screen
                Container {
                    visible: backend.callType == "video" && backend.callCameraEnabled && backend.hasLocalVideo && callSheet.swapVideos && backend.hasRemoteVideo
                    horizontalAlignment: HorizontalAlignment.Right
                    verticalAlignment: VerticalAlignment.Top
                    topPadding: ui.du(12.8)
                    rightPadding: ui.du(1.8)

                    Container {
                        preferredWidth: ui.du(7.8)
                        preferredHeight: ui.du(7.8)
                        navigation.focusPolicy: backend.isPassport ? NavigationFocusPolicy.NotFocusable : NavigationFocusPolicy.Focusable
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
                            filterColor: Color.create("#CC1C222B")
                            loadEffect: ImageViewLoadEffect.None
                            horizontalAlignment: HorizontalAlignment.Fill
                            verticalAlignment: VerticalAlignment.Fill
                        }

                        ImageView {
                            imageSource: "asset:///icons/ic_switch_camera.png"
                            filterColor: Color.White
                            loadEffect: ImageViewLoadEffect.None
                            preferredWidth: ui.du(4.4)
                            preferredHeight: ui.du(4.4)
                            horizontalAlignment: HorizontalAlignment.Center
                            verticalAlignment: VerticalAlignment.Center
                        }
                    }
                }

                // Bottom-left self-view PiP card (padding wrapper avoids DockLayout margin bug)
                Container {
                    visible: backend.callType == "video" && ((backend.hasLocalVideo && backend.callCameraEnabled && !callSheet.swapVideos) || (callSheet.swapVideos && backend.hasRemoteVideo))
                    horizontalAlignment: HorizontalAlignment.Left
                    verticalAlignment: VerticalAlignment.Bottom
                    leftPadding: ui.du(1.8)
                    bottomPadding: ui.du(14.4)

                    Container {
                        preferredWidth: ui.du(17.5)
                        preferredHeight: ui.du(23.5)
                        background: Color.create("#0098DB")
                        leftPadding: ui.px(2)
                        rightPadding: ui.px(2)
                        topPadding: ui.px(2)
                        bottomPadding: ui.px(2)
                        layout: DockLayout {
                        }

                        Container {
                            horizontalAlignment: HorizontalAlignment.Fill
                            verticalAlignment: VerticalAlignment.Fill
                            background: Color.Black
                            navigation.focusPolicy: backend.isPassport ? NavigationFocusPolicy.NotFocusable : NavigationFocusPolicy.Focusable
                            layout: DockLayout {
                            }
                            gestureHandlers: [
                                TapHandler {
                                    onTapped: {
                                        if (backend.hasRemoteVideo && backend.hasLocalVideo && backend.callCameraEnabled) {
                                            callSheet.swapVideos = !callSheet.swapVideos;
                                        }
                                    }
                                }
                            ]

                            ImageView {
                                image: callSheet.swapVideos ? backend.remoteVideoImage : backend.localVideoImage
                                loadEffect: ImageViewLoadEffect.None
                                scalingMethod: ScalingMethod.AspectFit
                                horizontalAlignment: HorizontalAlignment.Fill
                                verticalAlignment: VerticalAlignment.Fill
                            }
                        }
                    }
                }
            }

            Container {
                visible: callSheet.proximityBlocked
                preferredWidth: ui.px(2000)
                preferredHeight: ui.px(2000)
                horizontalAlignment: HorizontalAlignment.Fill
                verticalAlignment: VerticalAlignment.Fill
                background: Color.Black
                onTouch: {
                }
            }
        }
    }
}
