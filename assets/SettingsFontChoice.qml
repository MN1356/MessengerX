import bb.cascades 1.4

Container {
    id: choice
    property string text: ""
    property string indicator: ""
    property int scalePercent: 100
    property bool showChevron: false
    property bool expanded: false
    signal activated()

    horizontalAlignment: HorizontalAlignment.Fill
    focusPolicy: FocusPolicy.Key
    background: Color.create(focused ? backend.dividerColor : backend.surfaceBg)
    topPadding: ui.du(1.1)
    bottomPadding: ui.du(1.1)
    leftPadding: ui.du(1.7)
    rightPadding: ui.du(1.7)
    layout: StackLayout {
        orientation: LayoutOrientation.LeftToRight
    }
    gestureHandlers: [
        TapHandler {
            onTapped: choice.activated()
        }
    ]
    keyListeners: [
        KeyListener {
            onKeyReleased: {
                if (event.key == 13 || event.key == 10 || event.key == 32) {
                    choice.activated();
                }
            }
        }
    ]

    Label {
        text: choice.text
        textFormat: TextFormat.Plain
        multiline: true
        verticalAlignment: VerticalAlignment.Center
        layoutProperties: StackLayoutProperties { spaceQuota: 1 }
        textStyle {
            fontSize: FontSize.PercentageValue
            fontSizeValue: choice.scalePercent
            color: Color.create(backend.primaryText)
        }
    }

    Label {
        text: choice.indicator
        visible: choice.indicator.length > 0
        leftMargin: ui.du(1.0)
        verticalAlignment: VerticalAlignment.Center
        textStyle {
            fontSize: FontSize.PercentageValue
            fontSizeValue: choice.scalePercent
            color: Color.create(backend.incomingLinkColor)
        }
    }

    ImageView {
        visible: choice.showChevron
        imageSource: "asset:///icons/ic_back.png"
        loadEffect: ImageViewLoadEffect.None
        scalingMethod: ScalingMethod.AspectFit
        filterColor: Color.create(backend.primaryText)
        rotationZ: choice.expanded ? 90 : -90
        preferredWidth: ui.du(3.4)
        preferredHeight: preferredWidth
        leftMargin: ui.du(1.0)
        verticalAlignment: VerticalAlignment.Center
    }
}
