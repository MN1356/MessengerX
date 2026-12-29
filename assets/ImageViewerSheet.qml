import bb.cascades 1.4

Sheet {
    id: imageViewerSheet
    peekEnabled: false
    property string imageUrl: ""
    property bool isGif: false
    property variant galleryUrls: []
    property int galleryIndex: 0
    property real swipeStartX: 0
    property real swipeStartY: 0
    property bool swipeTracking: false
    property bool pinchActive: false
    property real zoomScale: 1.0

    function setImage(url) {
        imageViewerSheet.galleryUrls = url ? [url] : [];
        imageViewerSheet.galleryIndex = 0;
        imageViewerSheet.applyUrl(url);
    }

    function setGallery(url, urls) {
        var list = (urls && urls.length > 0) ? urls : (url ? [url] : []);
        var idx = url ? list.indexOf(url) : 0;
        if (idx < 0 && url) {
            list = [url].concat(list);
            idx = 0;
        }
        imageViewerSheet.galleryUrls = list;
        imageViewerSheet.galleryIndex = idx >= 0 ? idx : 0;
        imageViewerSheet.applyUrl(url || (list.length > 0 ? list[0] : ""));
    }

    function stepGallery(delta) {
        var list = imageViewerSheet.galleryUrls;
        if (!list || list.length <= 1) {
            return;
        }
        var next = (imageViewerSheet.galleryIndex + delta + list.length) % list.length;
        imageViewerSheet.galleryIndex = next;
        imageViewerSheet.applyUrl(list[next]);
    }

    function applyUrl(url) {
        imageUrl = url ? url : "";
        isGif = imageUrl.toLowerCase().indexOf(".gif") >= 0;
        if (isGif) {
            var safeSrc = imageUrl.replace(/&/g, "&amp;").replace(/'/g, "%27");
            gifWebView.loadHtml(
                "<!doctype html><html><body style='margin:0;background:#000;display:-webkit-flex;display:flex;-webkit-align-items:center;align-items:center;-webkit-justify-content:center;justify-content:center;width:100vw;height:100vh;overflow:hidden;'><img src='"
                + safeSrc + "' style='max-width:100%;max-height:100%;object-fit:contain;'/></body></html>",
                "file:///"
            );
        } else {
            imageViewerSheet.zoomScale = 1.0;
            imageViewerSheet.swipeTracking = false;
            imageViewerSheet.pinchActive = false;
            zoomScroll.resetViewableArea(ScrollAnimation.None);
        }
    }

    onClosed: {
        imageViewerSheet.destroy();
    }

    Page {
        actions: [
            ActionItem {
                title: backend.i18n.copy
                imageSource: "asset:///icons/ic_copy.png"
                ActionBar.placement: ActionBarPlacement.OnBar
                enabled: !imageViewerSheet.isGif && imageViewerSheet.imageUrl.length > 0
                onTriggered: {
                    backend.copyImageToClipboard(imageViewerSheet.imageUrl);
                }
            },
            ActionItem {
                title: backend.i18n.forward
                imageSource: "asset:///icons/ic_send.png"
                ActionBar.placement: ActionBarPlacement.OnBar
                enabled: imageViewerSheet.imageUrl.length > 0
                onTriggered: {
                    backend.shareImageExternal(imageViewerSheet.imageUrl);
                }
            },
            ActionItem {
                title: backend.i18n.openInPictures
                imageSource: "asset:///icons/ic_image.png"
                ActionBar.placement: ActionBarPlacement.InOverflow
                enabled: imageViewerSheet.imageUrl.length > 0
                onTriggered: {
                    backend.openInPicturesCard(imageViewerSheet.imageUrl);
                }
            }
        ]
        titleBar: TitleBar {
            title: imageViewerSheet.isGif ? "GIF" : backend.i18n.photoTitle
            dismissAction: ActionItem {
                title: backend.i18n.close
                onTriggered: {
                    imageViewerSheet.close();
                }
            }
            acceptAction: ActionItem {
                title: backend.i18n.download
                enabled: imageViewerSheet.imageUrl.length > 0
                onTriggered: {
                    backend.saveImage(imageViewerSheet.imageUrl);
                }
            }
        }

        Container {
            horizontalAlignment: HorizontalAlignment.Fill
            verticalAlignment: VerticalAlignment.Fill
            background: Color.Black
            layout: DockLayout {
            }
            onTouchCapture: {
                if (imageViewerSheet.isGif) {
                    return;
                }
                if (event.isDown()) {
                    if (imageViewerSheet.swipeTracking || zoomScroll.contentScale > 1.02 || imageViewerSheet.zoomScale > 1.02) {
                        imageViewerSheet.pinchActive = true;
                        imageViewerSheet.swipeTracking = false;
                    } else {
                        imageViewerSheet.pinchActive = false;
                        imageViewerSheet.swipeTracking = true;
                        imageViewerSheet.swipeStartX = event.windowX;
                        imageViewerSheet.swipeStartY = event.windowY;
                    }
                } else if (event.isCancel()) {
                    imageViewerSheet.pinchActive = true;
                    imageViewerSheet.swipeTracking = false;
                } else if (event.isUp()) {
                    var canSwipe = imageViewerSheet.swipeTracking
                        && !imageViewerSheet.pinchActive
                        && zoomScroll.contentScale <= 1.02
                        && imageViewerSheet.zoomScale <= 1.02
                        && imageViewerSheet.galleryUrls
                        && imageViewerSheet.galleryUrls.length > 1;
                    imageViewerSheet.swipeTracking = false;
                    if (canSwipe) {
                        var dx = event.windowX - imageViewerSheet.swipeStartX;
                        var dy = event.windowY - imageViewerSheet.swipeStartY;
                        if (Math.abs(dx) > 120 && Math.abs(dx) > Math.abs(dy) * 1.5) {
                            imageViewerSheet.stepGallery(dx > 0 ? -1 : 1);
                        }
                    }
                }
            }
            attachedObjects: [
                LayoutUpdateHandler {
                    onLayoutFrameChanged: {
                        viewerImage.preferredWidth = layoutFrame.width;
                        viewerImage.preferredHeight = layoutFrame.height;
                    }
                }
            ]

            ScrollView {
                id: zoomScroll
                visible: !imageViewerSheet.isGif
                horizontalAlignment: HorizontalAlignment.Fill
                verticalAlignment: VerticalAlignment.Fill
                scrollRole: ScrollRole.Main
                scrollViewProperties {
                    scrollMode: ScrollMode.Both
                    pinchToZoomEnabled: true
                    minContentScale: 1.0
                    maxContentScale: 5.0
                }
                gestureHandlers: [
                    DoubleTapHandler {
                        onDoubleTapped: {
                            imageViewerSheet.zoomScale = 1.0;
                            imageViewerSheet.swipeTracking = false;
                            imageViewerSheet.pinchActive = false;
                            zoomScroll.resetViewableArea(ScrollAnimation.Default);
                        }
                    }
                ]
                onViewableAreaChanging: {
                    imageViewerSheet.zoomScale = contentScale;
                    if (contentScale > 1.02) {
                        imageViewerSheet.pinchActive = true;
                        imageViewerSheet.swipeTracking = false;
                    }
                }
                onViewableAreaChanged: {
                    imageViewerSheet.zoomScale = contentScale;
                    if (contentScale > 1.02) {
                        imageViewerSheet.pinchActive = true;
                        imageViewerSheet.swipeTracking = false;
                    }
                }

                ImageView {
                    id: viewerImage
                    imageSource: imageViewerSheet.imageUrl
                    loadEffect: ImageViewLoadEffect.None
                    scalingMethod: ScalingMethod.AspectFit
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                }
            }

            WebView {
                id: gifWebView
                visible: imageViewerSheet.isGif
                horizontalAlignment: HorizontalAlignment.Fill
                verticalAlignment: VerticalAlignment.Fill
            }

            Container {
                visible: imageViewerSheet.galleryUrls && imageViewerSheet.galleryUrls.length > 1
                horizontalAlignment: HorizontalAlignment.Fill
                verticalAlignment: VerticalAlignment.Bottom
                leftPadding: ui.du(1.8)
                rightPadding: ui.du(1.8)
                bottomPadding: ui.du(2.0)
                layout: StackLayout { orientation: LayoutOrientation.LeftToRight }
                Container {
                    preferredWidth: ui.du(7.6)
                    preferredHeight: ui.du(7.6)
                    layout: DockLayout {}
                    gestureHandlers: [
                        TapHandler {
                            onTapped: { imageViewerSheet.stepGallery(-1); }
                        }
                    ]
                    ImageView {
                        imageSource: "asset:///icons/circle.png"
                        filterColor: Color.create("#99000000")
                        loadEffect: ImageViewLoadEffect.None
                        horizontalAlignment: HorizontalAlignment.Fill
                        verticalAlignment: VerticalAlignment.Fill
                    }
                    Label {
                        text: "\u2039"
                        horizontalAlignment: HorizontalAlignment.Center
                        verticalAlignment: VerticalAlignment.Center
                        textStyle {
                            fontSize: FontSize.XLarge
                            fontWeight: FontWeight.Bold
                            color: Color.White
                        }
                    }
                }
                Container {
                    layoutProperties: StackLayoutProperties { spaceQuota: 1 }
                }
                Container {
                    preferredWidth: ui.du(7.6)
                    preferredHeight: ui.du(7.6)
                    layout: DockLayout {}
                    gestureHandlers: [
                        TapHandler {
                            onTapped: { imageViewerSheet.stepGallery(1); }
                        }
                    ]
                    ImageView {
                        imageSource: "asset:///icons/circle.png"
                        filterColor: Color.create("#99000000")
                        loadEffect: ImageViewLoadEffect.None
                        horizontalAlignment: HorizontalAlignment.Fill
                        verticalAlignment: VerticalAlignment.Fill
                    }
                    Label {
                        text: "\u203A"
                        horizontalAlignment: HorizontalAlignment.Center
                        verticalAlignment: VerticalAlignment.Center
                        textStyle {
                            fontSize: FontSize.XLarge
                            fontWeight: FontWeight.Bold
                            color: Color.White
                        }
                    }
                }
            }
        }
    }
}
