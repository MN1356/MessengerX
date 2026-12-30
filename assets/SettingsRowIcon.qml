import bb.cascades 1.4

Container {
    id: icon
    property alias imageSource: glyph.imageSource
    property alias filterColor: glyph.filterColor
    property real textHeight: 0
    property real fixedWidth: 0

    preferredWidth: fixedWidth > 0 ? fixedWidth : ui.du(6.4) * backend.menuFontPercent / 100
    rightMargin: ui.du(1.8)
    verticalAlignment: VerticalAlignment.Center
    layout: DockLayout {}

    ImageView {
        id: glyph
        filterColor: Color.create(backend.lightMode ? "#111827" : "#F3F4F6")
        loadEffect: ImageViewLoadEffect.None
        scalingMethod: ScalingMethod.AspectFit
        preferredWidth: icon.textHeight > 0 ? Math.min(icon.preferredWidth, icon.textHeight) : icon.preferredWidth
        preferredHeight: preferredWidth
        horizontalAlignment: HorizontalAlignment.Center
        verticalAlignment: VerticalAlignment.Center
    }
}
