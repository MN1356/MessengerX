import bb.cascades 1.4

Container {
    id: detailRow
    property string title: ""
    property string detail: ""
    property string license: ""

    horizontalAlignment: HorizontalAlignment.Fill
    leftPadding: ui.du(2.4)
    rightPadding: ui.du(2.4)
    topPadding: ui.du(1.1)
    bottomPadding: ui.du(1.1)

    Container {
        horizontalAlignment: HorizontalAlignment.Fill
        layout: StackLayout { orientation: LayoutOrientation.LeftToRight }

        Label {
            text: detailRow.title
            textFormat: TextFormat.Plain
            multiline: true
            topMargin: 0
            bottomMargin: 0
            layoutProperties: StackLayoutProperties { spaceQuota: 1 }
            textStyle {
                fontSize: FontSize.Small
                fontWeight: FontWeight.Bold
                color: Color.create(backend.primaryText)
            }
        }

        Label {
            visible: detailRow.license.length > 0
            text: detailRow.license
            topMargin: 0
            bottomMargin: 0
            leftMargin: ui.du(0.6)
            textStyle {
                fontSize: FontSize.XXSmall
                color: Color.create(backend.secondaryText)
            }
        }
    }

    Label {
        visible: detailRow.detail.length > 0
        text: detailRow.detail
        textFormat: TextFormat.Plain
        multiline: true
        topMargin: ui.du(0.25)
        bottomMargin: 0
        horizontalAlignment: HorizontalAlignment.Fill
        textStyle {
            fontSize: FontSize.XSmall
            color: Color.create(backend.secondaryText)
        }
    }
}
