import bb.cascades 1.4

Container {
    id: picker
    property int activeCat: 0
    signal picked(string emoji)
    signal gifPicked(string gifUrl)
    signal backspaceRequested()

    horizontalAlignment: HorizontalAlignment.Fill
    preferredHeight: (picker.activeCat === 5 || picker.activeCat === 6) ? ui.du(34.0) : ui.du(28.0)
    background: Color.create(backend.composerBarBg)
    layout: StackLayout {
        orientation: LayoutOrientation.TopToBottom
    }

    function cpToStr(cp) {
        if (cp <= 0xFFFF) {
            return String.fromCharCode(cp);
        }
        var u = cp - 0x10000;
        return String.fromCharCode(0xD800 + (u >> 10), 0xDC00 + (u & 0x3FF));
    }

    function selectCategory(catIdx) {
        picker.activeCat = catIdx;
        var cps;
        if (catIdx === 0) {
            cps = [
                0x1F600, 0x1F603, 0x1F604, 0x1F601, 0x1F606, 0x1F605, 0x1F923,
                0x1F602, 0x1F642, 0x1F609, 0x1F60A, 0x1F607, 0x1F970, 0x1F60D,
                0x1F929, 0x1F618, 0x1F60B, 0x1F61C, 0x1F92A, 0x1F917, 0x1F92D,
                0x1F914, 0x1F610, 0x1F60F, 0x1F612, 0x1F644, 0x1F60C, 0x1F614,
                0x1F634, 0x1F973, 0x1F60E, 0x1F97A, 0x1F622, 0x1F62D, 0x1F621,
                0x1FAE0, 0x1FAE1, 0x1FAE2, 0x1FAE3, 0x1FAE4, 0x1FAE5, 0x1FAE8,
                0x1FAE9, 0x1F972, 0x1F978, 0x1F928, 0x1F631, 0x1F624, 0x1F92C,
                0x1F92E, 0x1F922, 0x1F975, 0x1F976, 0x1F974, 0x1F608, 0x1F47B,
                0x1F921
            ];
        } else if (catIdx === 1) {
            cps = [
                0x2764,  0x1F9E1, 0x1F49B, 0x1F49A, 0x1F499, 0x1F49C, 0x1F5A4,
                0x1F494, 0x1F495, 0x1F496, 0x1F498, 0x1F48B, 0x1FAF6, 0x1F44D,
                0x1F44E, 0x1F44C, 0x1F90C, 0x270C,  0x1F91E, 0x1F919, 0x1F44B,
                0x1F44F, 0x1F64C, 0x1F64F, 0x1F91D, 0x1F4AA, 0x1F979, 0x1F92F,
                0x1FA77, 0x1FA75, 0x1FA76, 0x1F90D, 0x1F90E, 0x1FAF0, 0x1FAF1,
                0x1FAF2, 0x1FAF5, 0x1FAF7, 0x1FAF8, 0x1F918, 0x1F91C, 0x1F91B,
                0x1F90F, 0x1F91F
            ];
        } else if (catIdx === 2) {
            cps = [
                0x1F436, 0x1F431, 0x1F42D, 0x1F430, 0x1F98A, 0x1F43B, 0x1F43C,
                0x1F428, 0x1F42F, 0x1F981, 0x1F437, 0x1F438, 0x1F435, 0x1F425,
                0x1F98B, 0x1F338, 0x1F339, 0x1F33B, 0x1F340, 0x2B50,  0x1F319,
                0x1FABC, 0x1FABD, 0x1FABB, 0x1FAB7, 0x1FABE, 0x1FABF, 0x1FACE,
                0x1FACF, 0x1FAB8, 0x1F408, 0x1F415, 0x1F99C, 0x1F422, 0x1F433,
                0x1F308, 0x2600,  0x26A1
            ];
        } else if (catIdx === 3) {
            cps = [
                0x1F34E, 0x1F353, 0x1F352, 0x1F351, 0x1F349, 0x1F34A, 0x1F34B,
                0x1F355, 0x1F354, 0x1F35F, 0x1F35C, 0x1F363, 0x1F370, 0x1F382,
                0x1F36B, 0x1F36D, 0x2615,  0x1F9CB, 0x1F37A, 0x1F377, 0x1F942,
                0x1FADA, 0x1FADB, 0x1FADC, 0x1FAD8, 0x1FAD9, 0x1FAD7, 0x1F950,
                0x1F95E, 0x1F957, 0x1F32E, 0x1F35D, 0x1F366, 0x1F369, 0x1F36A,
                0x1F964, 0x1F375
            ];
        } else {
            cps = [
                0x1F525, 0x2728,  0x1F389, 0x1F38A, 0x1F388, 0x1F381, 0x1F3C6,
                0x26BD,  0x1F3C0, 0x1F3AE, 0x1F3B5, 0x1F3B6, 0x1F3A4, 0x1F4F7,
                0x1F4F1, 0x1F4BB, 0x1F4A1, 0x1F4B0, 0x1F4AF, 0x2705,  0x274C,
                0x1F4A4, 0x1F4A5, 0x1F4A2, 0x1F4AC, 0x1F440, 0x1F480, 0x1F4A9,
                0x1FADF, 0x1FAA9, 0x1FA87, 0x1FA88, 0x1FA89, 0x1FAAC, 0x1F680,
                0x1F451, 0x1F48E, 0x1F3AF, 0x1F3B2, 0x1F3B8, 0x1F3AC, 0x1F514,
                0x1F4CC, 0x1F441, 0x1F916, 0x1F47D
            ];
        }
        var items = [];
        for (var i = 0; i < cps.length; ++i) {
            var cp = cps[i];
            items.push({
                hex: cp.toString(16),
                ch: picker.cpToStr(cp)
            });
        }
        emojiModel.clear();
        emojiModel.append(items);
    }

    function selectGifTab() {
        picker.activeCat = 5;
        picker.syncGifs();
        if (gifModel.size() === 0 && !backend.gifLoading) {
            backend.searchGifs(gifSearchField.text);
        }
    }

    function selectStickerTab() {
        picker.activeCat = 6;
        picker.syncGifs();
        if (gifModel.size() === 0 && !backend.stickerLoading) {
            backend.searchStickers(gifSearchField.text);
        }
    }

    function syncGifs() {
        gifModel.clear();
        var list = (picker.activeCat === 6) ? backend.stickerResults : backend.gifResults;
        if (list && list.length > 0) {
            gifModel.append(list);
        }
    }

    function cleanup() {
        backend.gifResultsChanged.disconnect(picker.syncGifs);
        backend.stickerResultsChanged.disconnect(picker.syncGifs);
    }

    onCreationCompleted: {
        picker.selectCategory(0);
        backend.gifResultsChanged.connect(picker.syncGifs);
        backend.stickerResultsChanged.connect(picker.syncGifs);
        picker.syncGifs();
    }

    // Category tabs + Backspace
    Container {
        horizontalAlignment: HorizontalAlignment.Fill
        leftPadding: ui.du(0.8)
        rightPadding: ui.du(0.8)
        topPadding: ui.du(0.5)
        bottomPadding: ui.du(0.5)
        layout: StackLayout {
            orientation: LayoutOrientation.LeftToRight
        }

        Container {
            layoutProperties: StackLayoutProperties { spaceQuota: 1 }
            preferredHeight: ui.du(5.4)
            background: picker.activeCat === 0 ? Color.create(backend.surfaceBg) : Color.Transparent
            layout: DockLayout {}
            gestureHandlers: [
                TapHandler {
                    onTapped: { picker.selectCategory(0); }
                }
            ]
            ImageView {
                imageSource: "asset:///emoji/1f600.png"
                loadEffect: ImageViewLoadEffect.None
                preferredWidth: ui.du(3.8)
                preferredHeight: ui.du(3.8)
                horizontalAlignment: HorizontalAlignment.Center
                verticalAlignment: VerticalAlignment.Center
            }
        }

        Container {
            layoutProperties: StackLayoutProperties { spaceQuota: 1 }
            preferredHeight: ui.du(5.4)
            background: picker.activeCat === 1 ? Color.create(backend.surfaceBg) : Color.Transparent
            layout: DockLayout {}
            gestureHandlers: [
                TapHandler {
                    onTapped: { picker.selectCategory(1); }
                }
            ]
            ImageView {
                imageSource: "asset:///emoji/2764.png"
                loadEffect: ImageViewLoadEffect.None
                preferredWidth: ui.du(3.8)
                preferredHeight: ui.du(3.8)
                horizontalAlignment: HorizontalAlignment.Center
                verticalAlignment: VerticalAlignment.Center
            }
        }

        Container {
            layoutProperties: StackLayoutProperties { spaceQuota: 1 }
            preferredHeight: ui.du(5.4)
            background: picker.activeCat === 2 ? Color.create(backend.surfaceBg) : Color.Transparent
            layout: DockLayout {}
            gestureHandlers: [
                TapHandler {
                    onTapped: { picker.selectCategory(2); }
                }
            ]
            ImageView {
                imageSource: "asset:///emoji/1f436.png"
                loadEffect: ImageViewLoadEffect.None
                preferredWidth: ui.du(3.8)
                preferredHeight: ui.du(3.8)
                horizontalAlignment: HorizontalAlignment.Center
                verticalAlignment: VerticalAlignment.Center
            }
        }

        Container {
            layoutProperties: StackLayoutProperties { spaceQuota: 1 }
            preferredHeight: ui.du(5.4)
            background: picker.activeCat === 3 ? Color.create(backend.surfaceBg) : Color.Transparent
            layout: DockLayout {}
            gestureHandlers: [
                TapHandler {
                    onTapped: { picker.selectCategory(3); }
                }
            ]
            ImageView {
                imageSource: "asset:///emoji/1f355.png"
                loadEffect: ImageViewLoadEffect.None
                preferredWidth: ui.du(3.8)
                preferredHeight: ui.du(3.8)
                horizontalAlignment: HorizontalAlignment.Center
                verticalAlignment: VerticalAlignment.Center
            }
        }

        Container {
            layoutProperties: StackLayoutProperties { spaceQuota: 1 }
            preferredHeight: ui.du(5.4)
            background: picker.activeCat === 4 ? Color.create(backend.surfaceBg) : Color.Transparent
            layout: DockLayout {}
            gestureHandlers: [
                TapHandler {
                    onTapped: { picker.selectCategory(4); }
                }
            ]
            ImageView {
                imageSource: "asset:///emoji/1f525.png"
                loadEffect: ImageViewLoadEffect.None
                preferredWidth: ui.du(3.8)
                preferredHeight: ui.du(3.8)
                horizontalAlignment: HorizontalAlignment.Center
                verticalAlignment: VerticalAlignment.Center
            }
        }

        Container {
            layoutProperties: StackLayoutProperties { spaceQuota: 1 }
            preferredHeight: ui.du(5.4)
            background: picker.activeCat === 5 ? Color.create(backend.surfaceBg) : Color.Transparent
            layout: DockLayout {}
            gestureHandlers: [
                TapHandler {
                    onTapped: { picker.selectGifTab(); }
                }
            ]
            Label {
                text: "GIF"
                horizontalAlignment: HorizontalAlignment.Center
                verticalAlignment: VerticalAlignment.Center
                textStyle {
                    fontSize: FontSize.Small
                    fontWeight: FontWeight.Bold
                    color: Color.create(picker.activeCat === 5 ? "#0084FF" : backend.secondaryText)
                }
            }
        }

        Container {
            layoutProperties: StackLayoutProperties { spaceQuota: 1.4 }
            preferredHeight: ui.du(5.4)
            background: picker.activeCat === 6 ? Color.create(backend.surfaceBg) : Color.Transparent
            layout: DockLayout {}
            gestureHandlers: [
                TapHandler {
                    onTapped: { picker.selectStickerTab(); }
                }
            ]
            Label {
                text: backend.i18n.stickersTab
                horizontalAlignment: HorizontalAlignment.Center
                verticalAlignment: VerticalAlignment.Center
                textStyle {
                    fontSize: FontSize.XXSmall
                    fontWeight: FontWeight.Bold
                    color: Color.create(picker.activeCat === 6 ? "#0084FF" : backend.secondaryText)
                }
            }
        }

        Container {
            preferredWidth: ui.du(7.2)
            preferredHeight: ui.du(5.4)
            layout: DockLayout {}
            gestureHandlers: [
                TapHandler {
                    onTapped: { picker.backspaceRequested(); }
                }
            ]
            Label {
                text: "\u232B"
                horizontalAlignment: HorizontalAlignment.Center
                verticalAlignment: VerticalAlignment.Center
                textStyle {
                    fontSize: FontSize.Medium
                    fontWeight: FontWeight.Bold
                    color: Color.create(backend.secondaryText)
                }
            }
        }
    }

    Container {
        horizontalAlignment: HorizontalAlignment.Fill
        preferredHeight: ui.px(1)
        background: Color.create(backend.dividerColor)
    }

    ListView {
        id: emojiGrid
        visible: picker.activeCat < 5
        scrollRole: (picker.visible && picker.activeCat < 5) ? ScrollRole.Main : ScrollRole.None
        horizontalAlignment: HorizontalAlignment.Fill
        layoutProperties: StackLayoutProperties {
            spaceQuota: 1
        }
        leftPadding: ui.du(0.4)
        rightPadding: ui.du(0.4)
        topPadding: ui.du(0.4)
        bottomPadding: ui.du(0.4)
        layout: GridListLayout {
            columnCount: 9
            cellAspectRatio: 1.0
            horizontalCellSpacing: ui.du(0.2)
            verticalCellSpacing: ui.du(0.2)
        }
        dataModel: ArrayDataModel {
            id: emojiModel
        }
        listItemComponents: [
            ListItemComponent {
                type: ""
                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    verticalAlignment: VerticalAlignment.Fill
                    layout: DockLayout {}
                    ImageView {
                        imageSource: ListItemData.hex ? ("asset:///emoji/" + ListItemData.hex + ".png") : ""
                        loadEffect: ImageViewLoadEffect.None
                        scalingMethod: ScalingMethod.AspectFit
                        preferredWidth: ui.du(6.4)
                        preferredHeight: ui.du(6.4)
                        horizontalAlignment: HorizontalAlignment.Center
                        verticalAlignment: VerticalAlignment.Center
                    }
                }
            }
        ]
        onTriggered: {
            var item = emojiModel.data(indexPath);
            if (item && item.ch) {
                picker.picked(item.ch);
            }
        }
    }

    Container {
        visible: picker.activeCat === 5 || picker.activeCat === 6
        horizontalAlignment: HorizontalAlignment.Fill
        layoutProperties: StackLayoutProperties {
            spaceQuota: 1
        }
        layout: StackLayout {
            orientation: LayoutOrientation.TopToBottom
        }

        Container {
            horizontalAlignment: HorizontalAlignment.Fill
            leftPadding: ui.du(1.0)
            rightPadding: ui.du(1.0)
            topPadding: ui.du(0.6)
            bottomPadding: ui.du(0.6)
            layout: StackLayout {
                orientation: LayoutOrientation.LeftToRight
            }
            TextField {
                id: gifSearchField
                hintText: backend.i18n.gifSearchHint
                layoutProperties: StackLayoutProperties {
                    spaceQuota: 1
                }
                input {
                    submitKey: SubmitKey.Search
                    onSubmitted: {
                        if (picker.activeCat === 6) {
                            backend.searchStickers(gifSearchField.text);
                        } else {
                            backend.searchGifs(gifSearchField.text);
                        }
                    }
                }
            }
            Button {
                leftMargin: ui.du(0.8)
                text: backend.i18n.search
                appearance: ControlAppearance.Primary
                focusPolicy: FocusPolicy.None
                onClicked: {
                    if (picker.activeCat === 6) {
                        backend.searchStickers(gifSearchField.text);
                    } else {
                        backend.searchGifs(gifSearchField.text);
                    }
                }
            }
        }

        Label {
            visible: (picker.activeCat === 6) ? (backend.stickerLoading || backend.stickerError.length > 0) : (backend.gifLoading || backend.gifError.length > 0)
            horizontalAlignment: HorizontalAlignment.Center
            leftMargin: ui.du(1.2)
            rightMargin: ui.du(1.2)
            topMargin: ui.du(0.4)
            bottomMargin: ui.du(0.4)
            multiline: true
            text: (picker.activeCat === 6) ? (backend.stickerLoading ? backend.i18n.loading : backend.stickerError) : (backend.gifLoading ? backend.i18n.loading : backend.gifError)
            textStyle {
                fontSize: FontSize.XSmall
                color: Color.create(((picker.activeCat === 6 ? backend.stickerError.length : backend.gifError.length) > 0) ? "#EF4444" : backend.secondaryText)
            }
        }

        ListView {
            id: gifGrid
            scrollRole: (picker.visible && (picker.activeCat === 5 || picker.activeCat === 6)) ? ScrollRole.Main : ScrollRole.None
            horizontalAlignment: HorizontalAlignment.Fill
            layoutProperties: StackLayoutProperties {
                spaceQuota: 1
            }
            leftPadding: ui.du(0.8)
            rightPadding: ui.du(0.8)
            bottomPadding: ui.du(0.6)
            layout: GridListLayout {
                columnCount: 3
                cellAspectRatio: 1.3
                horizontalCellSpacing: ui.du(0.5)
                verticalCellSpacing: ui.du(0.5)
            }
            dataModel: ArrayDataModel {
                id: gifModel
            }
            listItemComponents: [
                ListItemComponent {
                    type: ""
                    Container {
                        horizontalAlignment: HorizontalAlignment.Fill
                        verticalAlignment: VerticalAlignment.Fill
                        background: Color.create(backend.surfaceBg)
                        layout: DockLayout {}
                        ImageView {
                            imageSource: ListItemData.preview_url || ""
                            loadEffect: ImageViewLoadEffect.None
                            scalingMethod: ScalingMethod.AspectFill
                            horizontalAlignment: HorizontalAlignment.Fill
                            verticalAlignment: VerticalAlignment.Fill
                        }
                    }
                }
            ]
            onTriggered: {
                var item = gifModel.data(indexPath);
                if (item && item.gif_url) {
                    picker.gifPicked(item.gif_url);
                }
            }
        }
    }
}
