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
    property bool compact: false
    property bool detailedList: false
    property string swatchColor: ""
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
        leftPadding: ui.du(root.compact ? 2.0 : 2.4)
        rightPadding: ui.du(root.compact ? 2.0 : 2.4)
        minHeight: root.detailedList ? ui.du(11) - ui.px(1) : (root.compact ? ui.du(7.6) : 0)
        topPadding: ui.du(root.compact ? 1.2 : 1.4)
        bottomPadding: ui.du(root.compact ? 1.2 : 1.4)
        layout: StackLayout {
            orientation: LayoutOrientation.LeftToRight
        }

        SettingsRowIcon {
            imageSource: root.iconSource
            filterColor: Color.create(root.destructive ? "#EF4444" : (backend.lightMode ? "#111827" : "#F3F4F6"))
            fixedWidth: root.detailedList ? ui.du(7.0) : (root.compact ? ui.du(4.8) : 0)
            textHeight: root.detailedList || root.compact ? 0 : textLayout.layoutFrame.height
            rightMargin: ui.du(root.detailedList ? 2.8 : (root.compact ? 1.6 : 1.8))
        }

        Container {
            layoutProperties: StackLayoutProperties {
                spaceQuota: 1
            }
            verticalAlignment: VerticalAlignment.Center
            layout: StackLayout {
                orientation: LayoutOrientation.TopToBottom
            }
            attachedObjects: [
                LayoutUpdateHandler { id: textLayout }
            ]

            Label {
                text: root.title
                textFormat: TextFormat.Plain
                multiline: true
                topMargin: 0
                bottomMargin: 0
                textStyle {
                    fontSize: FontSize.PercentageValue
                    fontSizeValue: backend.menuFontPercent * (root.detailedList ? 1.15 : 1)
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
                    fontSize: FontSize.PercentageValue
                    fontSizeValue: backend.menuFontPercent * (root.detailedList ? 0.85 : 0.75)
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

        ImageView {
            visible: root.swatchColor.length > 0
            imageSource: "asset:///icons/circle.png"
            filterColor: Color.create(root.swatchColor.length > 0 ? root.swatchColor : "#0084FF")
            loadEffect: ImageViewLoadEffect.None
            preferredWidth: ui.du(2.6)
            preferredHeight: preferredWidth
            leftMargin: ui.du(0.8)
            verticalAlignment: VerticalAlignment.Center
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
        leftPadding: root.detailedList ? 0 : ui.du(root.compact ? 2.0 : 2.4)
        rightPadding: root.detailedList ? 0 : ui.du(root.compact ? 2.0 : 2.4)
        Container {
            horizontalAlignment: HorizontalAlignment.Fill
            preferredHeight: ui.px(1)
            background: Color.create(backend.dividerColor)
        }
    }
}
