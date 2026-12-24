import bb.cascades 1.4

Sheet {
    id: imageViewerSheet
    peekEnabled: false
    property string imageUrl: ""
    property bool isGif: false
    property variant galleryUrls: []
    property int galleryIndex: 0
    property real swipeStartX: 0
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
            var safeSrc = imageUrl.replace(/'/g, "%27");
            gifWebView.loadHtml(
                "<!doctype html><html><body style='margin:0;background:#000;display:-webkit-flex;display:flex;-webkit-align-items:center;align-items:center;-webkit-justify-content:center;justify-content:center;width:100vw;height:100vh;overflow:hidden;'><img src='"
                + safeSrc + "' style='max-width:100%;max-height:100%;object-fit:contain;'/></body></html>",
                "file:///"
            );
        } else {
            imageViewerSheet.zoomScale = 1.0;
            zoomScroll.resetViewableArea(ScrollAnimation.None);
        }
    }

    onClosed: {
        imageViewerSheet.destroy();
    }

    Page {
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
                            zoomScroll.resetViewableArea(ScrollAnimation.Default);
                        }
                    }
                ]
                onViewableAreaChanging: {
                    if (typeof xScale !== "undefined") {
                        imageViewerSheet.zoomScale = xScale;
                    } else if (typeof scale !== "undefined") {
                        imageViewerSheet.zoomScale = scale;
                    }
                }
                onTouch: {
                    if (event.isDown()) {
                        imageViewerSheet.swipeStartX = event.windowX;
                    } else if (event.isUp() && imageViewerSheet.zoomScale <= 1.05 && imageViewerSheet.galleryUrls && imageViewerSheet.galleryUrls.length > 1) {
                        var dx = event.windowX - imageViewerSheet.swipeStartX;
                        if (dx > 120) {
                            imageViewerSheet.stepGallery(-1);
                        } else if (dx < -120) {
                            imageViewerSheet.stepGallery(1);
                        }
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
