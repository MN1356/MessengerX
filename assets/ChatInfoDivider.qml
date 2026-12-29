import bb.cascades 1.4

Container {
    horizontalAlignment: HorizontalAlignment.Fill
    topPadding: ui.du(2)
    bottomPadding: ui.du(2)

    Container {
        horizontalAlignment: HorizontalAlignment.Fill
        preferredHeight: ui.px(1)
        background: Color.create(backend.dividerColor)
    }
}
