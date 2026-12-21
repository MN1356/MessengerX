import bb.cascades 1.4

Container {
    id: root
    property string iconSource: ""
    property string title: ""
    property string description: ""
    property string badgeText: ""
    property bool showChevron: false
    property bool showDivider: true
    property bool rowEnabled: true
    property bool destructive: false
    signal clicked()

    horizontalAlignment: HorizontalAlignment.Fill
    opacity: root.rowEnabled ? 1.0 : 0.45
    layout: StackLayout {
        orientation: LayoutOrientation.TopToBottom
    }
    gestureHandlers: [
        TapHandler {
            onTapped: {
                if (root.rowEnabled) {
                    root.clicked();
                }
            }
        }
    ]

    Container {
        horizontalAlignment: HorizontalAlignment.Fill
        leftPadding: ui.du(2.4)
        rightPadding: ui.du(2.4)
        topPadding: ui.du(1.4)
        bottomPadding: ui.du(1.4)
        layout: StackLayout {
            orientation: LayoutOrientation.LeftToRight
        }

        ImageView {
            imageSource: root.iconSource
            filterColor: Color.create(root.destructive ? "#EF4444" : (backend.lightMode ? "#111827" : "#F3F4F6"))
            loadEffect: ImageViewLoadEffect.None
            scalingMethod: ScalingMethod.AspectFit
            preferredWidth: ui.du(5.2)
            preferredHeight: ui.du(5.2)
            rightMargin: ui.du(1.8)
            verticalAlignment: VerticalAlignment.Center
        }

        Container {
            layoutProperties: StackLayoutProperties {
                spaceQuota: 1
            }
            verticalAlignment: VerticalAlignment.Center
            layout: StackLayout {
                orientation: LayoutOrientation.TopToBottom
            }

            Label {
                text: root.title
                textFormat: TextFormat.Plain
                multiline: true
                topMargin: 0
                bottomMargin: 0
                textStyle {
                    fontSize: FontSize.Medium
                    fontWeight: FontWeight.Normal
                    color: Color.create(root.destructive ? "#EF4444" : backend.primaryText)
                }
            }

            Label {
                visible: root.description.length > 0
                text: root.description
                textFormat: TextFormat.Plain
                multiline: true
                topMargin: ui.du(0.15)
                bottomMargin: 0
                textStyle {
                    fontSize: FontSize.XSmall
                    color: Color.create(backend.secondaryText)
                }
            }
        }

        Label {
            visible: root.badgeText.length > 0
            text: root.badgeText
            leftMargin: ui.du(0.8)
            verticalAlignment: VerticalAlignment.Center
            textStyle {
                fontSize: FontSize.XSmall
                color: Color.create(backend.secondaryText)
            }
        }

        Label {
            visible: root.showChevron
            text: "\u203A"
            leftMargin: ui.du(0.8)
            verticalAlignment: VerticalAlignment.Center
            textStyle {
                fontSize: FontSize.Large
                color: Color.create(backend.secondaryText)
            }
        }
    }

    Container {
        visible: root.showDivider
        horizontalAlignment: HorizontalAlignment.Fill
        leftPadding: ui.du(2.4)
        rightPadding: ui.du(2.4)
        Container {
            horizontalAlignment: HorizontalAlignment.Fill
            preferredHeight: ui.px(1)
            background: Color.create(backend.dividerColor)
        }
    }
}
