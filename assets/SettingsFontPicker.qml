import bb.cascades 1.4

Container {
    id: picker
    property string title: ""
    property string description: ""
    property string sampleText: ""
    property int selectedLevel: 1
    property int samplePercent: 100
    property variant sampleStyle: SystemDefaults.TextStyles.BodyText
    property bool bubbleSample: false
    property bool ready: false
    signal levelSelected(int level)

    horizontalAlignment: HorizontalAlignment.Fill
    leftPadding: ui.du(2.4)
    rightPadding: ui.du(2.4)
    topPadding: ui.du(1.4)
    bottomPadding: ui.du(1.6)

    Label {
        text: picker.title
        textFormat: TextFormat.Plain
        multiline: true
        horizontalAlignment: HorizontalAlignment.Fill
        topMargin: 0
        bottomMargin: ui.du(0.4)
        textStyle {
            fontSize: FontSize.PercentageValue
            fontSizeValue: backend.menuFontPercent
            color: Color.create(backend.primaryText)
        }
    }

    DropDown {
        horizontalAlignment: HorizontalAlignment.Fill
        Option { text: backend.i18n.fontSmall + " · " + backend.fontPercentForLevel(0) + "%"; value: 0; selected: picker.selectedLevel === 0 }
        Option { text: backend.i18n.fontNormal + " · " + backend.fontPercentForLevel(1) + "%"; value: 1; selected: picker.selectedLevel === 1 }
        Option { text: backend.i18n.fontMedium + " · " + backend.fontPercentForLevel(2) + "%"; value: 2; selected: picker.selectedLevel === 2 }
        Option { text: backend.i18n.fontLarge + " · " + backend.fontPercentForLevel(3) + "%"; value: 3; selected: picker.selectedLevel === 3 }
        Option { text: backend.i18n.fontXLarge + " · " + backend.fontPercentForLevel(4) + "%"; value: 4; selected: picker.selectedLevel === 4 }
        onSelectedValueChanged: {
            if (picker.ready && typeof selectedValue === "number" && selectedValue !== picker.selectedLevel) {
                picker.levelSelected(selectedValue);
            }
        }
    }

    Label {
        text: picker.description
        textFormat: TextFormat.Plain
        multiline: true
        topMargin: ui.du(0.35)
        bottomMargin: 0
        textStyle {
            fontSize: FontSize.PercentageValue
            fontSizeValue: backend.menuFontPercent * 0.75
            color: Color.create(backend.secondaryText)
        }
    }

    Container {
        horizontalAlignment: HorizontalAlignment.Fill
        topMargin: ui.du(0.8)
        leftPadding: picker.bubbleSample ? ui.du(1.35) : 0
        rightPadding: picker.bubbleSample ? ui.du(1.35) : 0
        topPadding: picker.bubbleSample ? ui.du(0.85) : 0
        bottomPadding: picker.bubbleSample ? ui.du(0.85) : 0
        background: picker.bubbleSample ? Color.create(backend.incomingBubbleBg) : Color.Transparent

        Label {
            horizontalAlignment: HorizontalAlignment.Fill
            text: picker.sampleText
            textFormat: TextFormat.Plain
            multiline: true
            topMargin: 0
            bottomMargin: 0
            textStyle {
                base: picker.sampleStyle
                fontSize: FontSize.PercentageValue
                fontSizeValue: picker.samplePercent
                color: Color.create(picker.bubbleSample ? backend.incomingText : backend.primaryText)
            }
        }
    }
}
