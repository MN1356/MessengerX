import bb.cascades 1.4

Sheet {
    id: loginSheet

    onCreationCompleted: {
        backend.loginSucceeded.connect(loginSheet.onLoginDone);
        backend.nativeLoginChanged.connect(loginSheet.syncNativeFields);
        if (backend.savedXs.length > 0) {
            xsField.text = backend.savedXs;
        }
        if (backend.savedCUser.length > 0) {
            cUserField.text = backend.savedCUser;
        }
        if (backend.savedDatr.length > 0) {
            datrField.text = backend.savedDatr;
        }
    }

    function initMode(mode) {
        if (mode == "cookies") {
            authMode.selectedIndex = 1;
        } else {
            authMode.selectedIndex = 0;
            if (backend.nativeStepType.length == 0 && !backend.busy) {
                backend.startNativeLogin("messenger-lite-android");
            }
        }
    }

    function onLoginDone() {
        loginSheet.close();
    }

    function modeForFieldType(t) {
        if (t == "password") {
            return TextFieldInputMode.Password;
        }
        if (t == "2fa_code") {
            return TextFieldInputMode.NumbersAndPunctuation;
        }
        if (t == "email") {
            return TextFieldInputMode.EmailAddress;
        }
        if (t == "phone_number") {
            return TextFieldInputMode.PhoneNumber;
        }
        return TextFieldInputMode.Text;
    }

    function flagsForFieldType(t) {
        if (t == "password" || t == "2fa_code" || t == "email" || t == "phone_number" || t == "username") {
            return TextInputFlag.AutoCorrectionOff | TextInputFlag.AutoCapitalizationOff | TextInputFlag.SpellCheckOff | TextInputFlag.PredictionOff;
        }
        return TextInputFlag.Default;
    }

    function syncNativeFields() {
        var fields = backend.nativeFields;
        if (fields.length > 0) {
            var f0 = fields[0];
            nfField0.hintText = f0.description && f0.description.length > 0 ? f0.description : (f0.name ? f0.name : f0.id);
            nfField0.inputMode = modeForFieldType(f0.type);
            nfField0.input.flags = flagsForFieldType(f0.type);
            nfField0.text = f0.default_value ? f0.default_value : "";
        } else {
            nfField0.text = "";
        }
        if (fields.length > 1) {
            var f1 = fields[1];
            nfField1.hintText = f1.description && f1.description.length > 0 ? f1.description : (f1.name ? f1.name : f1.id);
            nfField1.inputMode = modeForFieldType(f1.type);
            nfField1.input.flags = flagsForFieldType(f1.type);
            nfField1.text = f1.default_value ? f1.default_value : "";
        } else {
            nfField1.text = "";
        }
        if (fields.length > 2) {
            var f2 = fields[2];
            nfField2.hintText = f2.description && f2.description.length > 0 ? f2.description : (f2.name ? f2.name : f2.id);
            nfField2.inputMode = modeForFieldType(f2.type);
            nfField2.input.flags = flagsForFieldType(f2.type);
            nfField2.text = f2.default_value ? f2.default_value : "";
        } else {
            nfField2.text = "";
        }
    }

    function submitNative() {
        if (backend.nativeStepType == "cookies") {
            backend.submitNativeLogin({}, nativeCookiePaste.text);
            return;
        }
        var fields = backend.nativeFields;
        var inputs = {};
        if (fields.length > 0) {
            inputs[fields[0].id] = nfField0.text;
        }
        if (fields.length > 1) {
            inputs[fields[1].id] = nfField1.text;
        }
        if (fields.length > 2) {
            inputs[fields[2].id] = nfField2.text;
        }
        backend.submitNativeLogin(inputs, "");
    }

    onClosed: {
        backend.loginSucceeded.disconnect(loginSheet.onLoginDone);
        backend.nativeLoginChanged.disconnect(loginSheet.syncNativeFields);
        backend.resetNativeLogin();
        loginSheet.destroy();
    }

    Page {
        titleBar: TitleBar {
            title: backend.i18n.loginTitle
            dismissAction: ActionItem {
                title: backend.i18n.cancel
                onTriggered: {
                    loginSheet.close();
                }
            }
            acceptAction: ActionItem {
                title: authMode.selectedValue == "cookies" ? backend.i18n.logInAction : (backend.nativeStepId.indexOf("2fa") >= 0 || backend.nativeStepId.indexOf("code") >= 0 ? backend.i18n.verifyAction : backend.i18n.continueAction)
                enabled: !backend.busy && backend.nativeStepType != "display_and_wait" && (authMode.selectedValue == "cookies" || backend.nativeFields.length > 0 || backend.nativeStepType == "cookies")
                onTriggered: {
                    if (authMode.selectedValue == "cookies") {
                        backend.loginBundle(xsField.text, cUserField.text, datrField.text, pasteField.text);
                    } else {
                        loginSheet.submitNative();
                    }
                }
            }
        }

        Container {
            horizontalAlignment: HorizontalAlignment.Fill
            verticalAlignment: VerticalAlignment.Fill
            background: Color.create(backend.pageBg)

            ScrollView {
                scrollRole: ScrollRole.Main
                scrollViewProperties.scrollMode: ScrollMode.Vertical
                horizontalAlignment: HorizontalAlignment.Fill
                verticalAlignment: VerticalAlignment.Fill

            Container {
                horizontalAlignment: HorizontalAlignment.Fill
                background: Color.create(backend.pageBg)
                leftPadding: ui.du(2.5)
                rightPadding: ui.du(2.5)
                topPadding: ui.du(2)
                bottomPadding: ui.du(2.5)
                layout: StackLayout {
                    orientation: LayoutOrientation.TopToBottom
                }

                Container {
                    horizontalAlignment: HorizontalAlignment.Fill
                    bottomPadding: ui.du(1.5)
                    SegmentedControl {
                        id: authMode
                        Option {
                            text: backend.i18n.tabPassword
                            value: "native"
                            selected: true
                        }
                        Option {
                            text: backend.i18n.tabCookies
                            value: "cookies"
                        }
                        onSelectedValueChanged: {
                            if (selectedValue == "native" && backend.nativeStepType.length == 0 && !backend.busy) {
                                backend.startNativeLogin("messenger-lite-android");
                            }
                        }
                    }
                }

                Container {
                    visible: authMode.selectedValue == "native"
                    horizontalAlignment: HorizontalAlignment.Fill
                    layout: StackLayout {
                        orientation: LayoutOrientation.TopToBottom
                    }

                    Label {
                        text: backend.i18n.cookiesTip
                        multiline: true
                        bottomMargin: 8
                        textStyle {
                            fontSize: FontSize.XXSmall
                            color: Color.create(backend.secondaryText)
                        }
                    }

                    Container {
                        visible: backend.nativeInstructions.length > 0
                        bottomPadding: 12
                        Label {
                            text: backend.nativeInstructions
                            multiline: true
                            textStyle {
                                fontSize: FontSize.Small
                                color: Color.create(backend.primaryText)
                            }
                        }
                    }

                    Container {
                        visible: backend.nativeImageUrl.length > 0
                        bottomPadding: 12
                        horizontalAlignment: HorizontalAlignment.Center
                        Container {
                            background: Color.White
                            topPadding: ui.du(1.0)
                            bottomPadding: ui.du(1.0)
                            leftPadding: ui.du(1.0)
                            rightPadding: ui.du(1.0)
                            ImageView {
                                imageSource: backend.nativeImageUrl
                                loadEffect: ImageViewLoadEffect.None
                                scalingMethod: ScalingMethod.AspectFit
                                preferredWidth: ui.du(46)
                                preferredHeight: ui.du(18)
                                maxWidth: ui.du(46)
                                maxHeight: ui.du(18)
                            }
                        }
                    }

                    Container {
                        visible: backend.nativeFields.length > 0
                        bottomPadding: ui.du(1.0)
                        layout: StackLayout {
                            orientation: LayoutOrientation.TopToBottom
                        }
                        TextField {
                            id: nfField0
                            hintText: backend.i18n.emailOrPhone
                            input {
                                submitKey: backend.nativeFields.length == 1 ? SubmitKey.Done : SubmitKey.Next
                                onSubmitted: {
                                    if (backend.nativeFields.length == 1) {
                                        loginSheet.submitNative();
                                    } else {
                                        nfField1.requestFocus();
                                    }
                                }
                            }
                        }
                    }

                    Container {
                        visible: backend.nativeFields.length > 1
                        bottomPadding: ui.du(1.0)
                        layout: StackLayout {
                            orientation: LayoutOrientation.TopToBottom
                        }
                        TextField {
                            id: nfField1
                            hintText: backend.i18n.passwordHint
                            input {
                                submitKey: backend.nativeFields.length == 2 ? SubmitKey.Done : SubmitKey.Next
                                onSubmitted: {
                                    if (backend.nativeFields.length == 2) {
                                        loginSheet.submitNative();
                                    } else {
                                        nfField2.requestFocus();
                                    }
                                }
                            }
                        }
                    }

                    Container {
                        visible: backend.nativeFields.length > 2
                        bottomPadding: ui.du(1.0)
                        layout: StackLayout {
                            orientation: LayoutOrientation.TopToBottom
                        }
                        TextField {
                            id: nfField2
                            hintText: backend.i18n.inputHint
                            input {
                                submitKey: SubmitKey.Done
                                onSubmitted: {
                                    loginSheet.submitNative();
                                }
                            }
                        }
                    }

                    Container {
                        visible: backend.nativeFields.length > 0
                        topPadding: 6
                        bottomPadding: 8
                        horizontalAlignment: HorizontalAlignment.Fill
                        Button {
                            horizontalAlignment: HorizontalAlignment.Fill
                            text: backend.i18n.continueAction
                            enabled: !backend.busy
                            onClicked: {
                                loginSheet.submitNative();
                            }
                        }
                    }

                    Container {
                        visible: backend.nativeSelectOptions.length > 0
                        horizontalAlignment: HorizontalAlignment.Fill
                        layout: StackLayout {
                            orientation: LayoutOrientation.TopToBottom
                        }
                        Container {
                            visible: backend.nativeSelectOptions.length > 0
                            horizontalAlignment: HorizontalAlignment.Fill
                            bottomPadding: ui.du(0.9)
                            Button {
                                horizontalAlignment: HorizontalAlignment.Fill
                                maxWidth: ui.du(100)
                                minHeight: ui.du(8.0)
                                text: backend.nativeSelectOptions.length > 0 ? backend.nativeSelectOptions[0].label : ""
                                enabled: !backend.busy
                                onClicked: {
                                    var d = {};
                                    d[backend.nativeSelectFieldId] = backend.nativeSelectOptions[0].value;
                                    backend.submitNativeLogin(d, "");
                                }
                            }
                        }
                        Container {
                            visible: backend.nativeSelectOptions.length > 1
                            horizontalAlignment: HorizontalAlignment.Fill
                            bottomPadding: ui.du(0.9)
                            Button {
                                horizontalAlignment: HorizontalAlignment.Fill
                                maxWidth: ui.du(100)
                                minHeight: ui.du(8.0)
                                text: backend.nativeSelectOptions.length > 1 ? backend.nativeSelectOptions[1].label : ""
                                enabled: !backend.busy
                                onClicked: {
                                    var d = {};
                                    d[backend.nativeSelectFieldId] = backend.nativeSelectOptions[1].value;
                                    backend.submitNativeLogin(d, "");
                                }
                            }
                        }
                        Container {
                            visible: backend.nativeSelectOptions.length > 2
                            horizontalAlignment: HorizontalAlignment.Fill
                            bottomPadding: ui.du(0.9)
                            Button {
                                horizontalAlignment: HorizontalAlignment.Fill
                                maxWidth: ui.du(100)
                                minHeight: ui.du(8.0)
                                text: backend.nativeSelectOptions.length > 2 ? backend.nativeSelectOptions[2].label : ""
                                enabled: !backend.busy
                                onClicked: {
                                    var d = {};
                                    d[backend.nativeSelectFieldId] = backend.nativeSelectOptions[2].value;
                                    backend.submitNativeLogin(d, "");
                                }
                            }
                        }
                        Container {
                            visible: backend.nativeSelectOptions.length > 3
                            horizontalAlignment: HorizontalAlignment.Fill
                            bottomPadding: ui.du(0.9)
                            Button {
                                horizontalAlignment: HorizontalAlignment.Fill
                                maxWidth: ui.du(100)
                                minHeight: ui.du(8.0)
                                text: backend.nativeSelectOptions.length > 3 ? backend.nativeSelectOptions[3].label : ""
                                enabled: !backend.busy
                                onClicked: {
                                    var d = {};
                                    d[backend.nativeSelectFieldId] = backend.nativeSelectOptions[3].value;
                                    backend.submitNativeLogin(d, "");
                                }
                            }
                        }
                    }

                    Container {
                        visible: backend.nativeStepType == "cookies"
                        horizontalAlignment: HorizontalAlignment.Fill
                        bottomPadding: 10
                        layout: StackLayout {
                            orientation: LayoutOrientation.TopToBottom
                        }
                        TextArea {
                            id: nativeCookiePaste
                            hintText: backend.i18n.pasteCookiesHint
                            textFormat: TextFormat.Plain
                            autoSize.maxLineCount: 4
                            input {
                                flags: TextInputFlag.AutoCorrectionOff | TextInputFlag.AutoCapitalizationOff | TextInputFlag.SpellCheckOff | TextInputFlag.PredictionOff
                            }
                        }
                        Button {
                            topMargin: 8
                            horizontalAlignment: HorizontalAlignment.Fill
                            maxWidth: ui.du(100)
                            text: backend.i18n.verifyCookies
                            enabled: !backend.busy
                            onClicked: {
                                loginSheet.submitNative();
                            }
                        }
                    }

                    Container {
                        visible: backend.nativeStepType == "recaptcha"
                        horizontalAlignment: HorizontalAlignment.Fill
                        bottomPadding: 10
                        layout: StackLayout {
                            orientation: LayoutOrientation.TopToBottom
                        }
                        WebView {
                            id: recaptchaWebView
                            horizontalAlignment: HorizontalAlignment.Fill
                            preferredHeight: ui.du(52)
                            url: backend.nativeStepType == "recaptcha" ? backend.nativeWebviewUrl : ""
                            settings.javaScriptEnabled: true
                            function isAllowedRecaptchaUrl(u) {
                                var s = ("" + u).toLowerCase();
                                if (s.indexOf("https://") !== 0) {
                                    return false;
                                }
                                var rest = s.substring(8);
                                var cut = rest.length;
                                var sep;
                                sep = rest.indexOf("/"); if (sep >= 0 && sep < cut) cut = sep;
                                sep = rest.indexOf("?"); if (sep >= 0 && sep < cut) cut = sep;
                                sep = rest.indexOf("#"); if (sep >= 0 && sep < cut) cut = sep;
                                var host = rest.substring(0, cut);
                                var at = host.lastIndexOf("@");
                                if (at >= 0) {
                                    return false;
                                }
                                var colon = host.indexOf(":");
                                if (colon >= 0) {
                                    host = host.substring(0, colon);
                                }
                                var allowed = ["facebook.com", "fbcdn.net", "google.com", "gstatic.com", "recaptcha.net"];
                                for (var i = 0; i < allowed.length; i++) {
                                    var d = allowed[i];
                                    var suffix = "." + d;
                                    var pos = host.length - suffix.length;
                                    if (host === d || (pos > 0 && host.indexOf(suffix, pos) === pos)) {
                                        return true;
                                    }
                                }
                                return false;
                            }
                            onLoadingChanged: {
                                if (loadRequest.status == WebLoadStatus.Succeeded && isAllowedRecaptchaUrl(loadRequest.url)) {
                                    recaptchaWebView.evaluateJavaScript(
                                        "window.FbLoginRecaptcha={onRecaptcha:function(d){try{var p=(typeof d==='string')?JSON.parse(d):d;var t=(p&&p['g-recaptcha-response'])?p['g-recaptcha-response']:'';if(t){navigator.cascades.postMessage('recaptcha_token:'+t);}}catch(e){}}};",
                                        JavaScriptWorld.Normal
                                    );
                                }
                            }
                            onMessageReceived: {
                                if (message && message.data && isAllowedRecaptchaUrl(recaptchaWebView.url)) {
                                    var msgStr = "" + message.data;
                                    if (msgStr.indexOf("recaptcha_token:") === 0 && !backend.busy) {
                                        var tok = msgStr.substring(16);
                                        if (tok.length > 0) {
                                            backend.submitNativeLogin({"recaptcha_token": tok}, "");
                                        }
                                    }
                                }
                            }
                        }
                        Button {
                            topMargin: 8
                            horizontalAlignment: HorizontalAlignment.Fill
                            text: backend.i18n.tabCookies
                            enabled: !backend.busy
                            onClicked: {
                                authMode.selectedIndex = 1;
                            }
                        }
                    }

                    Container {
                        visible: backend.nativeStepType == "display_and_wait"
                        topPadding: 8
                        bottomPadding: 8
                        horizontalAlignment: HorizontalAlignment.Center
                        layout: StackLayout {
                            orientation: LayoutOrientation.TopToBottom
                        }
                        ActivityIndicator {
                            horizontalAlignment: HorizontalAlignment.Center
                            running: backend.nativeStepType == "display_and_wait"
                            preferredWidth: 48
                            preferredHeight: 48
                        }
                        Label {
                            topMargin: 8
                            text: backend.i18n.waitingApproval
                            textStyle {
                                fontSize: FontSize.Small
                                color: Color.create(backend.secondaryText)
                            }
                        }
                    }

                    Container {
                        visible: backend.nativeCanCancel || (backend.nativeStepType.length == 0 && !backend.busy)
                        topPadding: 6
                        horizontalAlignment: HorizontalAlignment.Fill
                        layout: StackLayout {
                            orientation: LayoutOrientation.LeftToRight
                        }
                        Container {
                            visible: backend.nativeCanCancel
                            Button {
                                text: backend.i18n.tryAnotherWay
                                enabled: backend.nativeCanCancel
                                onClicked: {
                                    backend.cancelNativeLogin();
                                }
                            }
                        }
                        Container {
                            visible: backend.nativeStepType.length == 0 && !backend.busy
                            Button {
                                text: backend.i18n.reloadSignIn
                                onClicked: {
                                    backend.startNativeLogin("messenger-lite-android");
                                }
                            }
                        }
                    }
                }

                Container {
                    visible: authMode.selectedValue == "cookies"
                    horizontalAlignment: HorizontalAlignment.Fill
                    layout: StackLayout {
                        orientation: LayoutOrientation.TopToBottom
                    }

                    Label {
                        text: backend.i18n.quickPasteLabel
                    multiline: true
                    textStyle {
                        fontSize: FontSize.Small
                        color: Color.create(backend.secondaryText)
                    }
                }
                TextArea {
                    id: pasteField
                    topMargin: 8
                    hintText: backend.i18n.quickPasteHint
                    textFormat: TextFormat.Plain
                    autoSize.maxLineCount: 4
                    input {
                        flags: TextInputFlag.AutoCorrectionOff | TextInputFlag.AutoCapitalizationOff | TextInputFlag.SpellCheckOff | TextInputFlag.PredictionOff
                    }
                    onTextChanging: {
                        var parsed = backend.extractCookieFields(text);
                        if (parsed.xs && parsed.xs.length > 0) {
                            xsField.text = parsed.xs;
                        }
                        if (parsed.c_user && parsed.c_user.length > 0) {
                            cUserField.text = parsed.c_user;
                        }
                        if (parsed.datr && parsed.datr.length > 0) {
                            datrField.text = parsed.datr;
                        }
                    }
                }

                Label {
                    text: "xs"
                    topMargin: 16
                    textStyle {
                        fontSize: FontSize.Small
                        fontWeight: FontWeight.Bold
                    }
                }
                TextField {
                    id: xsField
                    hintText: backend.i18n.xsHint
                    inputMode: TextFieldInputMode.Text
                    input {
                        flags: TextInputFlag.AutoCorrectionOff | TextInputFlag.AutoCapitalizationOff | TextInputFlag.SpellCheckOff | TextInputFlag.PredictionOff
                    }
                }

                Label {
                    text: "c_user"
                    topMargin: 16
                    textStyle {
                        fontSize: FontSize.Small
                        fontWeight: FontWeight.Bold
                    }
                }
                TextField {
                    id: cUserField
                    hintText: backend.i18n.cUserHint
                    inputMode: TextFieldInputMode.NumbersAndPunctuation
                    input {
                        flags: TextInputFlag.AutoCorrectionOff | TextInputFlag.AutoCapitalizationOff | TextInputFlag.SpellCheckOff | TextInputFlag.PredictionOff
                    }
                }

                Label {
                    text: "datr"
                    topMargin: 16
                    textStyle {
                        fontSize: FontSize.Small
                        fontWeight: FontWeight.Bold
                    }
                }
                TextField {
                    id: datrField
                    hintText: backend.i18n.datrHint
                    inputMode: TextFieldInputMode.Text
                    input {
                        flags: TextInputFlag.AutoCorrectionOff | TextInputFlag.AutoCapitalizationOff | TextInputFlag.SpellCheckOff | TextInputFlag.PredictionOff
                        submitKey: SubmitKey.Done
                        onSubmitted: {
                            backend.loginBundle(xsField.text, cUserField.text, datrField.text, pasteField.text);
                        }
                    }
                }

                    Container {
                        topPadding: 18
                        horizontalAlignment: HorizontalAlignment.Center
                        Button {
                            text: backend.i18n.loginWithCookiesBtn
                            enabled: !backend.busy
                            onClicked: {
                                backend.loginBundle(xsField.text, cUserField.text, datrField.text, pasteField.text);
                            }
                        }
                    }
                }

                Container {
                    visible: backend.lastError.length > 0
                    horizontalAlignment: HorizontalAlignment.Fill
                    topMargin: 16
                    leftPadding: 14
                    rightPadding: 14
                    topPadding: 10
                    bottomPadding: 10
                    background: Color.create(backend.lightMode ? "#FEE2E2" : "#4A1414")
                    Label {
                        text: backend.lastError
                        multiline: true
                        textStyle {
                            fontSize: FontSize.Small
                            color: Color.create(backend.lightMode ? "#B91C1C" : "#FF9E9E")
                        }
                    }
                }

                Container {
                    topPadding: 16
                    horizontalAlignment: HorizontalAlignment.Center
                    ActivityIndicator {
                        running: backend.busy
                        preferredWidth: 48
                        preferredHeight: 48
                    }
                }
            }
        }
        }
    }
}
