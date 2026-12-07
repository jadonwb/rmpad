import QtQuick
import QtQuick.Controls
import QtQuick.Controls.Material
import QtQuick.Layouts
import QtQuick.Shapes

ApplicationWindow {
    id: win
    // Equal minimum and maximum sizes tell Wayland/Hyprland to float and center
    // this compact utility window over the active workspace instead of tiling it.
    width: 520
    height: 560
    minimumWidth: 520
    maximumWidth: 520
    minimumHeight: 560
    maximumHeight: 560
    visible: true
    title: "reMarkable Pad"
    color: theme.background

    Material.theme: theme.light ? Material.Light : Material.Dark
    Material.accent: theme.accent
    Material.background: theme.background
    Material.foreground: theme.foreground

    readonly property bool rightToLeft: Qt.application.layoutDirection === Qt.RightToLeft
    // 0 = Target selection tab, 1 = Settings tab.
    property int activeTab: backend.hasConfiguredTablet ? 0 : 1
    property bool helpVisible: false
    property int highlightedWindow: -1

    // Settings editor state (written atomically to ~/.config/rmpad/config.json on Save).
    property string editingOriginalName: ""
    property string formMode: "ssh"
    property bool formStretch: true
    property bool formDefault: true

    readonly property color chromeBg: theme.light
        ? Qt.darker(theme.background, 1.04)
        : Qt.lighter(theme.background, 1.14)
    readonly property color cardBg: theme.light
        ? Qt.darker(theme.background, 1.02)
        : Qt.lighter(theme.background, 1.07)
    readonly property color hairline: Qt.alpha(theme.foreground, theme.light ? 0.14 : 0.12)
    readonly property color hoverFill: Qt.alpha(theme.foreground, theme.light ? 0.06 : 0.07)
    readonly property color mutedText: Qt.alpha(theme.foreground, 0.56)
    readonly property color successColor: theme.colors.green || "#3FB950"
    readonly property color errorColor: theme.colors.red || "#F85149"
    readonly property color warnColor: theme.colors.yellow || "#D29922"
    readonly property int cardRadius: Math.min(8, theme.radius > 0 ? theme.radius : 6)
    readonly property int controlRadius: Math.min(6, theme.radius > 0 ? theme.radius : 4)

    readonly property bool typing: (activeFocusItem instanceof TextInput)
                                   || (activeFocusItem instanceof TextEdit)
                                   || helpVisible

    readonly property var icons: ({
        pen: "M16.5 3.5 L20.5 7.5 L8 20 H4 V16 Z M13.5 6.5 L17.5 10.5",
        monitor: "M3 5 H21 V16 H3 Z M8 20 H16 M12 16 V20",
        crop: "M6 3 V18 H21 M3 6 H18 V21",
        refresh: "M19 12 A7 7 0 1 1 17 7 M19 4 V9 H14",
        stop: "M6 6 H18 V18 H6 Z",
        plus: "M12 5 V19 M5 12 H19",
        check: "M5 13 L9.5 17.5 L19 7"
    })

    component VectorIcon: Item {
        id: iconRoot
        property string pathData: ""
        property color iconColor: theme.foreground
        property real strokeWidth: 1.8
        implicitWidth: 16
        implicitHeight: 16

        Shape {
            anchors.centerIn: parent
            width: 24
            height: 24
            scale: Math.min(iconRoot.width, iconRoot.height) / 24.0
            preferredRendererType: Shape.CurveRenderer

            ShapePath {
                fillColor: "transparent"
                strokeColor: iconRoot.iconColor
                strokeWidth: iconRoot.strokeWidth
                capStyle: ShapePath.RoundCap
                joinStyle: ShapePath.RoundJoin
                PathSvg { path: iconRoot.pathData }
            }
        }
    }

    onActiveTabChanged: {
        if (activeTab === 0)
            win.contentItem.forceActiveFocus()
    }

    function loadTabletIntoForm(tablet) {
        editingOriginalName = tablet.name || ""
        nameField.text = tablet.name || ""
        formMode = tablet.mode === "tcp" ? "tcp" : "ssh"
        hostField.text = tablet.host || ""
        tcpField.text = tablet.tcp || ""
        portField.text = String(tablet.port || 2002)
        formStretch = tablet.stretch === undefined ? true : Boolean(tablet.stretch)
        formDefault = Boolean(tablet.isDefault)
        backend.clearTestMessage()
    }

    function startNewTabletForm() {
        editingOriginalName = ""
        nameField.text = ""
        formMode = "ssh"
        hostField.text = "root@10.11.99.1"
        tcpField.text = "10.11.99.1:2002"
        portField.text = "2002"
        formStretch = true
        formDefault = !backend.hasConfiguredTablet
        backend.clearTestMessage()
        if (activeTab === 1)
            nameField.focusInput()
    }

    function syncFormSelection() {
        if (backend.tablets.length === 0) {
            if (editingOriginalName !== "" || nameField.text === "")
                startNewTabletForm()
            return
        }
        for (let i = 0; i < backend.tablets.length; ++i) {
            if (backend.tablets[i].name === editingOriginalName) {
                loadTabletIntoForm(backend.tablets[i])
                return
            }
        }
        for (let j = 0; j < backend.tablets.length; ++j) {
            if (backend.tablets[j].isDefault) {
                loadTabletIntoForm(backend.tablets[j])
                return
            }
        }
        loadTabletIntoForm(backend.tablets[0])
    }

    function saveCurrentForm() {
        const wasEmpty = !backend.hasConfiguredTablet
        const parsedPort = parseInt(portField.text, 10)
        const ok = backend.saveTablet(
            win.editingOriginalName,
            nameField.text,
            win.formMode,
            hostField.text,
            tcpField.text,
            isNaN(parsedPort) ? 2002 : parsedPort,
            win.formStretch,
            win.formDefault
        )
        if (ok) {
            win.editingOriginalName = nameField.text.trim()
            if (wasEmpty)
                win.activeTab = 0
        }
    }

    function initialLetter(cls, title) {
        const src = (cls || title || "?").trim()
        return src.length > 0 ? src.charAt(0).toUpperCase() : "?"
    }

    Component.onCompleted: syncFormSelection()

    Connections {
        target: backend
        function onConfigChanged() {
            if (win.editingOriginalName !== "") {
                let found = false
                for (let i = 0; i < backend.tablets.length; ++i) {
                    if (backend.tablets[i].name === win.editingOriginalName) {
                        found = true
                        break
                    }
                }
                if (!found)
                    win.syncFormSelection()
            }
        }
        function onHideForPickRequested() {
            win.hide()
        }
        function onRestoreAfterPickRequested() {
            win.show()
            win.raise()
            win.requestActivate()
            backend.refreshWindows()
        }
        function onTargetActivated() {
            if (backend.autoCloseOnTarget)
                Qt.quit()
        }
    }

    Shortcut { sequence: "1"; enabled: !win.typing; onActivated: win.activeTab = 0 }
    Shortcut { sequence: "2"; enabled: !win.typing; onActivated: win.activeTab = 1 }
    Shortcut { sequence: "D"; enabled: !win.typing && win.activeTab === 0 && backend.hasConfiguredTablet && !backend.busy; onActivated: backend.startDesktop() }
    Shortcut { sequence: "P"; enabled: !win.typing && win.activeTab === 0 && backend.hasConfiguredTablet && !backend.busy; onActivated: backend.startPick() }
    Shortcut { sequence: "S"; enabled: !win.typing && backend.running && !backend.busy; onActivated: backend.stopSession() }
    Shortcut { sequence: "R"; enabled: !win.typing && win.activeTab === 0; onActivated: { backend.refreshWindows(); backend.refreshStatus() } }
    Shortcut {
        sequence: "Down"
        enabled: !win.typing && win.activeTab === 0 && backend.windows.length > 0
        onActivated: win.highlightedWindow = Math.min(backend.windows.length - 1, win.highlightedWindow + 1)
    }
    Shortcut {
        sequence: "Up"
        enabled: !win.typing && win.activeTab === 0 && backend.windows.length > 0
        onActivated: win.highlightedWindow = Math.max(0, win.highlightedWindow - 1)
    }
    Shortcut {
        sequence: "Return"
        enabled: !win.typing && win.activeTab === 0 && win.highlightedWindow >= 0 && win.highlightedWindow < backend.windows.length && !backend.busy
        onActivated: backend.startWindow(backend.windows[win.highlightedWindow].address)
    }
    Shortcut { sequence: "?"; enabled: !win.typing; onActivated: win.helpVisible = true }
    Shortcut { sequence: "Escape"; enabled: win.helpVisible; onActivated: win.helpVisible = false }
    Shortcut { sequence: "Escape"; enabled: !win.typing && !win.helpVisible; onActivated: Qt.quit() }
    Shortcut { sequence: "Q"; enabled: !win.typing; onActivated: Qt.quit() }
    Shortcut { sequence: "Ctrl+Q"; onActivated: Qt.quit() }

    Item {
        anchors.fill: parent
        LayoutMirroring.enabled: win.rightToLeft
        LayoutMirroring.childrenInherit: true

        ColumnLayout {
            anchors.fill: parent
            spacing: 0

            // Compact Omarchy header bar
            Rectangle {
                Layout.fillWidth: true
                Layout.preferredHeight: 48
                color: win.chromeBg

                RowLayout {
                    anchors.fill: parent
                    anchors.leftMargin: 16
                    anchors.rightMargin: 12
                    spacing: 10

                    VectorIcon {
                        pathData: win.icons.pen
                        iconColor: backend.connected ? theme.accent : theme.foreground
                        implicitWidth: 16
                        implicitHeight: 16
                    }

                    Label {
                        text: "reMarkable Pad"
                        font.pixelSize: 14
                        font.weight: Font.DemiBold
                        color: theme.foreground
                    }

                    // Subtle live status pill
                    Rectangle {
                        objectName: "statusPill"
                        Layout.preferredHeight: 20
                        implicitWidth: statusPillRow.implicitWidth + 12
                        radius: 10
                        color: backend.connected
                               ? Qt.alpha(win.successColor, 0.16)
                               : (backend.running
                                  ? Qt.alpha(win.warnColor, 0.16)
                                  : Qt.alpha(theme.foreground, 0.08))

                        RowLayout {
                            id: statusPillRow
                            anchors.centerIn: parent
                            spacing: 5

                            Rectangle {
                                Layout.preferredWidth: 6
                                Layout.preferredHeight: 6
                                radius: 3
                                color: backend.connected
                                       ? win.successColor
                                       : (backend.running ? win.warnColor : win.mutedText)
                            }

                            Label {
                                text: backend.connected
                                      ? qsTr("Connected")
                                      : (backend.running ? qsTr("Waiting") : qsTr("Stopped"))
                                font.pixelSize: 11
                                font.weight: Font.Medium
                                color: backend.connected
                                       ? win.successColor
                                       : (backend.running ? win.warnColor : win.mutedText)
                            }
                        }
                    }

                    Item { Layout.fillWidth: true }

                    // Flat hairline segmented tab switcher
                    Rectangle {
                        Layout.preferredHeight: 28
                        implicitWidth: segRow.implicitWidth + 4
                        radius: win.controlRadius
                        color: theme.background
                        border.width: 1
                        border.color: win.hairline

                        RowLayout {
                            id: segRow
                            anchors.centerIn: parent
                            spacing: 2

                            Rectangle {
                                objectName: "targetTabButton"
                                Layout.preferredHeight: 22
                                implicitWidth: targetTabLbl.implicitWidth + 20
                                radius: Math.max(2, win.controlRadius - 2)
                                color: win.activeTab === 0
                                       ? theme.accent
                                       : (targetTabMouse.containsMouse ? win.hoverFill : "transparent")

                                Label {
                                    id: targetTabLbl
                                    anchors.centerIn: parent
                                    text: qsTr("Target")
                                    font.pixelSize: 12
                                    font.weight: win.activeTab === 0 ? Font.DemiBold : Font.Normal
                                    color: win.activeTab === 0 ? theme.accentForeground : theme.foreground
                                }

                                MouseArea {
                                    id: targetTabMouse
                                    anchors.fill: parent
                                    hoverEnabled: true
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: {
                                        win.activeTab = 0
                                        backend.refreshWindows()
                                    }
                                }
                            }

                            Rectangle {
                                objectName: "settingsTabButton"
                                Layout.preferredHeight: 22
                                implicitWidth: settingsTabLbl.implicitWidth + 20
                                radius: Math.max(2, win.controlRadius - 2)
                                color: win.activeTab === 1
                                       ? theme.accent
                                       : (settingsTabMouse.containsMouse ? win.hoverFill : "transparent")

                                Label {
                                    id: settingsTabLbl
                                    anchors.centerIn: parent
                                    text: qsTr("Settings")
                                    font.pixelSize: 12
                                    font.weight: win.activeTab === 1 ? Font.DemiBold : Font.Normal
                                    color: win.activeTab === 1 ? theme.accentForeground : theme.foreground
                                }

                                MouseArea {
                                    id: settingsTabMouse
                                    anchors.fill: parent
                                    hoverEnabled: true
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: win.activeTab = 1
                                }
                            }
                        }
                    }

                    // Subtle shortcuts trigger
                    Rectangle {
                        objectName: "helpButton"
                        Layout.preferredWidth: 26
                        Layout.preferredHeight: 26
                        radius: win.controlRadius
                        color: helpBtnMouse.containsMouse ? win.hoverFill : "transparent"

                        Label {
                            anchors.centerIn: parent
                            text: "?"
                            font.pixelSize: 13
                            font.weight: Font.DemiBold
                            color: win.mutedText
                        }

                        MouseArea {
                            id: helpBtnMouse
                            anchors.fill: parent
                            hoverEnabled: true
                            cursorShape: Qt.PointingHandCursor
                            onClicked: win.helpVisible = !win.helpVisible
                        }
                    }
                }

                Rectangle {
                    anchors.left: parent.left
                    anchors.right: parent.right
                    anchors.bottom: parent.bottom
                    height: 1
                    color: win.hairline
                }
            }

            // Main content stack
            StackLayout {
                objectName: "tabStack"
                Layout.fillWidth: true
                Layout.fillHeight: true
                currentIndex: win.activeTab

                // PAGE 0: TARGET SELECTION
                Item {
                    // Empty state when no reMarkable is configured
                    ColumnLayout {
                        objectName: "unconfiguredNotice"
                        anchors.centerIn: parent
                        width: Math.min(parent.width - 64, 360)
                        spacing: 12
                        visible: !backend.hasConfiguredTablet

                        Rectangle {
                            Layout.alignment: Qt.AlignHCenter
                            Layout.preferredWidth: 44
                            Layout.preferredHeight: 44
                            radius: win.cardRadius
                            color: Qt.alpha(theme.accent, 0.14)

                            VectorIcon {
                                anchors.centerIn: parent
                                pathData: win.icons.pen
                                iconColor: theme.accent
                                implicitWidth: 20
                                implicitHeight: 20
                            }
                        }

                        Label {
                            Layout.fillWidth: true
                            horizontalAlignment: Text.AlignHCenter
                            wrapMode: Text.Wrap
                            text: qsTr("Configure a reMarkable to connect to first")
                            font.pixelSize: 16
                            font.weight: Font.DemiBold
                            color: theme.foreground
                        }

                        Label {
                            Layout.fillWidth: true
                            horizontalAlignment: Text.AlignHCenter
                            wrapMode: Text.Wrap
                            text: qsTr("Add your tablet's SSH host or TCP address in Settings. The same config file is shared with the rmpad CLI.")
                            font.pixelSize: 12
                            color: win.mutedText
                        }

                        Rectangle {
                            objectName: "goToSettingsButton"
                            Layout.alignment: Qt.AlignHCenter
                            Layout.topMargin: 6
                            Layout.preferredHeight: 34
                            implicitWidth: goSetLbl.implicitWidth + 32
                            radius: win.controlRadius
                            color: goSetMouse.containsMouse ? Qt.lighter(theme.accent, 1.06) : theme.accent

                            Label {
                                id: goSetLbl
                                anchors.centerIn: parent
                                text: qsTr("Open Settings")
                                font.pixelSize: 13
                                font.weight: Font.DemiBold
                                color: theme.accentForeground
                            }

                            MouseArea {
                                id: goSetMouse
                                anchors.fill: parent
                                hoverEnabled: true
                                cursorShape: Qt.PointingHandCursor
                                onClicked: win.activeTab = 1
                            }
                        }
                    }

                    // Target selection UI when at least one tablet is configured
                    ColumnLayout {
                        objectName: "targetControls"
                        anchors.fill: parent
                        anchors.margins: 16
                        spacing: 14
                        visible: backend.hasConfiguredTablet

                        // Active session status banner
                        Rectangle {
                            objectName: "activeSessionBanner"
                            Layout.fillWidth: true
                            visible: backend.running
                            implicitHeight: bannerRow.implicitHeight + 20
                            radius: win.cardRadius
                            color: win.cardBg
                            border.width: 1
                            border.color: backend.connected
                                          ? Qt.alpha(win.successColor, 0.55)
                                          : Qt.alpha(win.warnColor, 0.55)

                            RowLayout {
                                id: bannerRow
                                anchors.fill: parent
                                anchors.margins: 10
                                spacing: 10

                                ColumnLayout {
                                    Layout.fillWidth: true
                                    spacing: 2

                                    Label {
                                        Layout.fillWidth: true
                                        elide: Text.ElideRight
                                        text: backend.connected
                                              ? qsTr("Active on %1").arg(backend.activeTablet)
                                              : qsTr("Waiting for Pad Mode on %1").arg(backend.activeTablet)
                                        font.pixelSize: 13
                                        font.weight: Font.DemiBold
                                        color: theme.foreground
                                    }

                                    Label {
                                        Layout.fillWidth: true
                                        elide: Text.ElideRight
                                        text: backend.mappedRect !== ""
                                              ? qsTr("%1 · %2").arg(backend.targetLabel).arg(backend.mappedRect)
                                              : backend.targetLabel
                                        font.pixelSize: 12
                                        color: win.mutedText
                                    }
                                }

                                Rectangle {
                                    objectName: "stopButton"
                                    Layout.preferredHeight: 30
                                    implicitWidth: stopRow.implicitWidth + 20
                                    radius: win.controlRadius
                                    color: stopMouse.containsMouse
                                           ? Qt.alpha(win.errorColor, 0.22)
                                           : Qt.alpha(win.errorColor, 0.12)
                                    border.width: 1
                                    border.color: Qt.alpha(win.errorColor, 0.38)
                                    opacity: backend.busy ? 0.5 : 1.0

                                    RowLayout {
                                        id: stopRow
                                        anchors.centerIn: parent
                                        spacing: 6

                                        VectorIcon {
                                            pathData: win.icons.stop
                                            iconColor: win.errorColor
                                            implicitWidth: 11
                                            implicitHeight: 11
                                        }

                                        Label {
                                            text: qsTr("Stop")
                                            font.pixelSize: 12
                                            font.weight: Font.DemiBold
                                            color: win.errorColor
                                        }
                                    }

                                    MouseArea {
                                        id: stopMouse
                                        anchors.fill: parent
                                        hoverEnabled: true
                                        enabled: !backend.busy
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: backend.stopSession()
                                    }
                                }
                            }
                        }

                        // Compact tablet chip selector (only shown when multiple tablets exist)
                        RowLayout {
                            Layout.fillWidth: true
                            spacing: 6
                            visible: backend.tablets.length > 1

                            Label {
                                text: qsTr("Tablet")
                                font.pixelSize: 11
                                font.weight: Font.Medium
                                color: win.mutedText
                            }

                            Flickable {
                                Layout.fillWidth: true
                                Layout.preferredHeight: 28
                                clip: true
                                contentWidth: chipRow.implicitWidth
                                contentHeight: 28

                                Row {
                                    id: chipRow
                                    spacing: 6

                                    Repeater {
                                        model: backend.tablets

                                        Rectangle {
                                            required property var modelData
                                            readonly property bool isSelected: modelData.name === backend.selectedTablet
                                            height: 26
                                            width: chipLbl.implicitWidth + 20
                                            radius: win.controlRadius
                                            color: isSelected
                                                   ? Qt.alpha(theme.accent, 0.16)
                                                   : (chipMouse.containsMouse ? win.hoverFill : win.cardBg)
                                            border.width: 1
                                            border.color: isSelected ? theme.accent : win.hairline

                                            Label {
                                                id: chipLbl
                                                anchors.centerIn: parent
                                                text: modelData.name
                                                font.pixelSize: 12
                                                font.weight: isSelected ? Font.DemiBold : Font.Normal
                                                color: isSelected ? theme.accent : theme.foreground
                                            }

                                            MouseArea {
                                                id: chipMouse
                                                anchors.fill: parent
                                                hoverEnabled: true
                                                cursorShape: Qt.PointingHandCursor
                                                onClicked: backend.selectedTablet = modelData.name
                                            }
                                        }
                                    }
                                }
                            }
                        }

                        // Display & screen region target tiles
                        RowLayout {
                            Layout.fillWidth: true
                            spacing: 10

                            // Whole Desktop card
                            Rectangle {
                                id: deskCard
                                objectName: "wholeDesktopButton"
                                readonly property bool isCurrent: backend.running && backend.targetKind === "desktop"
                                Layout.fillWidth: true
                                Layout.preferredHeight: 62
                                radius: win.cardRadius
                                color: deskCard.isCurrent
                                       ? Qt.alpha(theme.accent, 0.14)
                                       : (deskMouse.containsMouse ? win.hoverFill : win.cardBg)
                                border.width: 1
                                border.color: deskCard.isCurrent
                                              ? theme.accent
                                              : (deskMouse.containsMouse ? Qt.alpha(theme.foreground, 0.25) : win.hairline)
                                opacity: (backend.busy || backend.picking) ? 0.55 : 1.0

                                RowLayout {
                                    anchors.fill: parent
                                    anchors.leftMargin: 12
                                    anchors.rightMargin: 12
                                    spacing: 10

                                    Rectangle {
                                        Layout.preferredWidth: 34
                                        Layout.preferredHeight: 34
                                        radius: win.controlRadius
                                        color: deskCard.isCurrent
                                               ? Qt.alpha(theme.accent, 0.2)
                                               : Qt.alpha(theme.foreground, 0.06)

                                        VectorIcon {
                                            anchors.centerIn: parent
                                            pathData: win.icons.monitor
                                            iconColor: deskCard.isCurrent ? theme.accent : theme.foreground
                                            implicitWidth: 18
                                            implicitHeight: 18
                                        }
                                    }

                                    ColumnLayout {
                                        Layout.fillWidth: true
                                        spacing: 2

                                        Label {
                                            Layout.fillWidth: true
                                            elide: Text.ElideRight
                                            text: qsTr("Whole Desktop")
                                            font.pixelSize: 13
                                            font.weight: Font.DemiBold
                                            color: theme.foreground
                                        }

                                        Label {
                                            Layout.fillWidth: true
                                            elide: Text.ElideRight
                                            text: qsTr("Full display area")
                                            font.pixelSize: 11
                                            color: win.mutedText
                                        }
                                    }
                                }

                                MouseArea {
                                    id: deskMouse
                                    anchors.fill: parent
                                    hoverEnabled: true
                                    enabled: !backend.busy && !backend.picking
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: backend.startDesktop()
                                }
                            }

                            // Pick Region card
                            Rectangle {
                                id: pickCard
                                objectName: "pickRegionButton"
                                readonly property bool isCurrent: backend.running && backend.targetKind === "region"
                                Layout.fillWidth: true
                                Layout.preferredHeight: 62
                                radius: win.cardRadius
                                color: pickCard.isCurrent
                                       ? Qt.alpha(theme.accent, 0.14)
                                       : (pickMouse.containsMouse ? win.hoverFill : win.cardBg)
                                border.width: 1
                                border.color: pickCard.isCurrent
                                              ? theme.accent
                                              : (pickMouse.containsMouse ? Qt.alpha(theme.foreground, 0.25) : win.hairline)
                                opacity: (backend.busy || backend.picking) ? 0.55 : 1.0

                                RowLayout {
                                    anchors.fill: parent
                                    anchors.leftMargin: 12
                                    anchors.rightMargin: 12
                                    spacing: 10

                                    Rectangle {
                                        Layout.preferredWidth: 34
                                        Layout.preferredHeight: 34
                                        radius: win.controlRadius
                                        color: Qt.alpha(theme.accent, 0.14)

                                        VectorIcon {
                                            anchors.centerIn: parent
                                            pathData: win.icons.crop
                                            iconColor: theme.accent
                                            implicitWidth: 18
                                            implicitHeight: 18
                                        }
                                    }

                                    ColumnLayout {
                                        Layout.fillWidth: true
                                        spacing: 2

                                        Label {
                                            Layout.fillWidth: true
                                            elide: Text.ElideRight
                                            text: qsTr("Pick Region")
                                            font.pixelSize: 13
                                            font.weight: Font.DemiBold
                                            color: theme.foreground
                                        }

                                        Label {
                                            Layout.fillWidth: true
                                            elide: Text.ElideRight
                                            text: qsTr("Drag box on screen")
                                            font.pixelSize: 11
                                            color: win.mutedText
                                        }
                                    }
                                }

                                MouseArea {
                                    id: pickMouse
                                    anchors.fill: parent
                                    hoverEnabled: true
                                    enabled: !backend.busy && !backend.picking
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: backend.startPick()
                                }
                            }
                        }

                        // Open Windows list across all workspaces
                        ColumnLayout {
                            Layout.fillWidth: true
                            Layout.fillHeight: true
                            spacing: 8

                            RowLayout {
                                Layout.fillWidth: true
                                spacing: 8

                                Label {
                                    text: qsTr("Open Windows")
                                    font.pixelSize: 12
                                    font.weight: Font.DemiBold
                                    color: win.mutedText
                                }

                                Label {
                                    visible: backend.tablets.length === 1
                                    text: "· " + backend.selectedTablet
                                    font.pixelSize: 12
                                    color: win.mutedText
                                }

                                Item { Layout.fillWidth: true }

                                Rectangle {
                                    objectName: "refreshWindowsButton"
                                    Layout.preferredWidth: 26
                                    Layout.preferredHeight: 26
                                    radius: win.controlRadius
                                    color: refreshMouse.containsMouse ? win.hoverFill : "transparent"

                                    VectorIcon {
                                        anchors.centerIn: parent
                                        pathData: win.icons.refresh
                                        iconColor: win.mutedText
                                        implicitWidth: 14
                                        implicitHeight: 14
                                    }

                                    MouseArea {
                                        id: refreshMouse
                                        anchors.fill: parent
                                        hoverEnabled: true
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: {
                                            backend.refreshWindows()
                                            backend.refreshStatus()
                                        }
                                    }
                                }
                            }

                            Rectangle {
                                Layout.fillWidth: true
                                Layout.fillHeight: true
                                radius: win.cardRadius
                                color: win.cardBg
                                border.width: 1
                                border.color: win.hairline

                                ListView {
                                    id: windowList
                                    objectName: "windowList"
                                    anchors.fill: parent
                                    anchors.margins: 6
                                    clip: true
                                    spacing: 4
                                    model: backend.windows

                                    delegate: Rectangle {
                                        required property int index
                                        required property var modelData
                                        readonly property bool isActiveTarget: backend.running
                                            && backend.targetKind === "window"
                                            && backend.targetValue === modelData.address
                                        readonly property bool isHighlighted: index === win.highlightedWindow

                                        width: windowList.width
                                        height: 50
                                        radius: win.controlRadius
                                        color: isActiveTarget
                                               ? Qt.alpha(theme.accent, 0.14)
                                               : ((winMouse.containsMouse || isHighlighted) ? win.hoverFill : "transparent")
                                        border.width: (isActiveTarget || isHighlighted) ? 1 : 0
                                        border.color: isActiveTarget ? theme.accent : win.hairline

                                        RowLayout {
                                            anchors.fill: parent
                                            anchors.leftMargin: 10
                                            anchors.rightMargin: 10
                                            spacing: 10

                                            // App icon with crisp monogram fallback
                                            Rectangle {
                                                Layout.preferredWidth: 30
                                                Layout.preferredHeight: 30
                                                radius: win.controlRadius
                                                color: appIconImg.hasRealIcon
                                                       ? "transparent"
                                                       : Qt.alpha(theme.accent, 0.14)

                                                Image {
                                                    id: appIconImg
                                                    readonly property bool hasRealIcon: status === Image.Ready && implicitWidth > 4
                                                    anchors.centerIn: parent
                                                    width: 24
                                                    height: 24
                                                    sourceSize.width: 24
                                                    sourceSize.height: 24
                                                    smooth: true
                                                    source: "image://appicon/" + encodeURIComponent(modelData.className || "")
                                                    visible: hasRealIcon
                                                }

                                                Label {
                                                    anchors.centerIn: parent
                                                    visible: !appIconImg.hasRealIcon
                                                    text: win.initialLetter(modelData.className, modelData.title)
                                                    font.pixelSize: 13
                                                    font.weight: Font.DemiBold
                                                    color: theme.accent
                                                }
                                            }

                                            ColumnLayout {
                                                Layout.fillWidth: true
                                                spacing: 1

                                                Label {
                                                    Layout.fillWidth: true
                                                    elide: Text.ElideRight
                                                    text: modelData.title !== "" ? modelData.title : modelData.className
                                                    font.pixelSize: 13
                                                    font.weight: Font.Medium
                                                    color: theme.foreground
                                                }

                                                Label {
                                                    Layout.fillWidth: true
                                                    elide: Text.ElideRight
                                                    text: modelData.className + " · " + modelData.sizeLabel
                                                    font.pixelSize: 11
                                                    color: win.mutedText
                                                }
                                            }

                                            // Workspace badge
                                            Rectangle {
                                                visible: modelData.workspace > 0
                                                Layout.preferredHeight: 20
                                                implicitWidth: wsLbl.implicitWidth + 12
                                                radius: Math.min(4, win.controlRadius)
                                                color: isActiveTarget
                                                       ? Qt.alpha(theme.accent, 0.22)
                                                       : Qt.alpha(theme.foreground, 0.07)

                                                Label {
                                                    id: wsLbl
                                                    anchors.centerIn: parent
                                                    text: qsTr("WS %1").arg(modelData.workspace)
                                                    font.pixelSize: 10
                                                    font.weight: Font.Medium
                                                    color: isActiveTarget ? theme.accent : win.mutedText
                                                }
                                            }
                                        }

                                        MouseArea {
                                            id: winMouse
                                            anchors.fill: parent
                                            hoverEnabled: true
                                            enabled: !backend.busy && !backend.picking
                                            cursorShape: Qt.PointingHandCursor
                                            onEntered: win.highlightedWindow = index
                                            onClicked: backend.startWindow(modelData.address)
                                        }
                                    }
                                }

                                Label {
                                    anchors.centerIn: parent
                                    visible: windowList.count === 0
                                    text: qsTr("No open windows detected")
                                    font.pixelSize: 12
                                    color: win.mutedText
                                }
                            }
                        }
                    }
                }

                // PAGE 1: SETTINGS (edits ~/.config/rmpad/config.json directly)
                Item {
                    Flickable {
                        anchors.fill: parent
                        clip: true
                        contentWidth: width
                        contentHeight: settingsCol.implicitHeight + 32

                        ColumnLayout {
                            id: settingsCol
                            x: 20
                            y: 16
                            width: parent.width - 40
                            spacing: 14

                            // Compact horizontal tablet strip at top (zero sidebar cramping)
                            RowLayout {
                                Layout.fillWidth: true
                                spacing: 6

                                Flickable {
                                    Layout.fillWidth: true
                                    Layout.preferredHeight: 30
                                    clip: true
                                    contentWidth: savedChipsRow.implicitWidth
                                    contentHeight: 30

                                    Row {
                                        id: savedChipsRow
                                        spacing: 6

                                        Repeater {
                                            model: backend.tablets

                                            Rectangle {
                                                required property var modelData
                                                readonly property bool selected: modelData.name === win.editingOriginalName
                                                height: 28
                                                width: savedChipRow.implicitWidth + 18
                                                radius: win.controlRadius
                                                color: selected
                                                       ? Qt.alpha(theme.accent, 0.16)
                                                       : (savedChipMouse.containsMouse ? win.hoverFill : win.cardBg)
                                                border.width: 1
                                                border.color: selected ? theme.accent : win.hairline

                                                Row {
                                                    id: savedChipRow
                                                    anchors.centerIn: parent
                                                    spacing: 6

                                                    Label {
                                                        text: modelData.name
                                                        font.pixelSize: 12
                                                        font.weight: selected ? Font.DemiBold : Font.Normal
                                                        color: selected ? theme.accent : theme.foreground
                                                    }

                                                    Label {
                                                        visible: Boolean(modelData.isDefault) && backend.tablets.length > 1
                                                        text: qsTr("Default")
                                                        font.pixelSize: 10
                                                        color: win.mutedText
                                                        anchors.verticalCenter: parent.verticalCenter
                                                    }
                                                }

                                                MouseArea {
                                                    id: savedChipMouse
                                                    anchors.fill: parent
                                                    hoverEnabled: true
                                                    cursorShape: Qt.PointingHandCursor
                                                    onClicked: win.loadTabletIntoForm(modelData)
                                                }
                                            }
                                        }

                                        Rectangle {
                                            objectName: "addTabletButton"
                                            height: 28
                                            width: addRow.implicitWidth + 16
                                            radius: win.controlRadius
                                            color: win.editingOriginalName === ""
                                                   ? Qt.alpha(theme.accent, 0.14)
                                                   : (addBtnMouse.containsMouse ? win.hoverFill : "transparent")
                                            border.width: 1
                                            border.color: win.editingOriginalName === "" ? theme.accent : win.hairline

                                            Row {
                                                id: addRow
                                                anchors.centerIn: parent
                                                spacing: 4

                                                VectorIcon {
                                                    anchors.verticalCenter: parent.verticalCenter
                                                    pathData: win.icons.plus
                                                    iconColor: theme.accent
                                                    implicitWidth: 12
                                                    implicitHeight: 12
                                                }

                                                Label {
                                                    text: qsTr("Add tablet")
                                                    font.pixelSize: 12
                                                    font.weight: Font.Medium
                                                    color: theme.accent
                                                }
                                            }

                                            MouseArea {
                                                id: addBtnMouse
                                                anchors.fill: parent
                                                hoverEnabled: true
                                                cursorShape: Qt.PointingHandCursor
                                                onClicked: win.startNewTabletForm()
                                            }
                                        }
                                    }
                                }
                            }

                            Rectangle {
                                Layout.fillWidth: true
                                Layout.preferredHeight: 1
                                color: win.hairline
                            }

                            FormField {
                                id: nameField
                                objectName: "nameField"
                                label: qsTr("Name")
                                placeholderText: qsTr("Paper Pro")
                                onAccepted: win.saveCurrentForm()
                            }

                            // Transport toggle row
                            RowLayout {
                                Layout.fillWidth: true
                                spacing: 8

                                Label {
                                    text: qsTr("Connection")
                                    font.pixelSize: 12
                                    font.weight: Font.Medium
                                    color: Qt.alpha(theme.foreground, 0.72)
                                }

                                Item { Layout.fillWidth: true }

                                Rectangle {
                                    Layout.preferredHeight: 28
                                    implicitWidth: modeSegRow.implicitWidth + 4
                                    radius: win.controlRadius
                                    color: win.cardBg
                                    border.width: 1
                                    border.color: win.hairline

                                    RowLayout {
                                        id: modeSegRow
                                        anchors.centerIn: parent
                                        spacing: 2

                                        Rectangle {
                                            objectName: "sshModeButton"
                                            Layout.preferredHeight: 22
                                            implicitWidth: sshLbl.implicitWidth + 18
                                            radius: Math.max(2, win.controlRadius - 2)
                                            color: win.formMode === "ssh"
                                                   ? theme.accent
                                                   : (sshMouse.containsMouse ? win.hoverFill : "transparent")

                                            Label {
                                                id: sshLbl
                                                anchors.centerIn: parent
                                                text: qsTr("SSH Tunnel")
                                                font.pixelSize: 12
                                                font.weight: win.formMode === "ssh" ? Font.DemiBold : Font.Normal
                                                color: win.formMode === "ssh" ? theme.accentForeground : theme.foreground
                                            }

                                            MouseArea {
                                                id: sshMouse
                                                anchors.fill: parent
                                                hoverEnabled: true
                                                cursorShape: Qt.PointingHandCursor
                                                onClicked: win.formMode = "ssh"
                                            }
                                        }

                                        Rectangle {
                                            objectName: "tcpModeButton"
                                            Layout.preferredHeight: 22
                                            implicitWidth: tcpLbl.implicitWidth + 18
                                            radius: Math.max(2, win.controlRadius - 2)
                                            color: win.formMode === "tcp"
                                                   ? theme.accent
                                                   : (tcpMouse.containsMouse ? win.hoverFill : "transparent")

                                            Label {
                                                id: tcpLbl
                                                anchors.centerIn: parent
                                                text: qsTr("Direct TCP")
                                                font.pixelSize: 12
                                                font.weight: win.formMode === "tcp" ? Font.DemiBold : Font.Normal
                                                color: win.formMode === "tcp" ? theme.accentForeground : theme.foreground
                                            }

                                            MouseArea {
                                                id: tcpMouse
                                                anchors.fill: parent
                                                hoverEnabled: true
                                                cursorShape: Qt.PointingHandCursor
                                                onClicked: win.formMode = "tcp"
                                            }
                                        }
                                    }
                                }
                            }

                            // SSH host + port fields
                            RowLayout {
                                Layout.fillWidth: true
                                spacing: 10
                                visible: win.formMode === "ssh"

                                FormField {
                                    id: hostField
                                    objectName: "hostField"
                                    Layout.fillWidth: true
                                    label: qsTr("SSH Host")
                                    placeholderText: qsTr("root@10.11.99.1")
                                    onAccepted: win.saveCurrentForm()
                                }

                                FormField {
                                    id: portField
                                    objectName: "portField"
                                    Layout.fillWidth: false
                                    Layout.preferredWidth: 88
                                    label: qsTr("Port")
                                    placeholderText: "2002"
                                    inputMethodHints: Qt.ImhDigitsOnly
                                    onAccepted: win.saveCurrentForm()
                                }
                            }

                            // Direct TCP field
                            FormField {
                                id: tcpField
                                objectName: "tcpField"
                                visible: win.formMode === "tcp"
                                label: qsTr("TCP Address")
                                placeholderText: qsTr("10.11.99.1:2002")
                                onAccepted: win.saveCurrentForm()
                            }

                            // Clean hairline option rows
                            Rectangle {
                                objectName: "stretchRow"
                                Layout.fillWidth: true
                                Layout.preferredHeight: 42
                                radius: win.controlRadius
                                color: stretchMouse.containsMouse ? win.hoverFill : win.cardBg
                                border.width: 1
                                border.color: win.hairline

                                RowLayout {
                                    anchors.fill: parent
                                    anchors.leftMargin: 12
                                    anchors.rightMargin: 12
                                    spacing: 10

                                    ColumnLayout {
                                        Layout.fillWidth: true
                                        spacing: 1

                                        Label {
                                            text: qsTr("Stretch to fill target")
                                            font.pixelSize: 12
                                            font.weight: Font.Medium
                                            color: theme.foreground
                                        }
                                        Label {
                                            text: qsTr("Reach every edge of the selected window or screen")
                                            font.pixelSize: 11
                                            color: win.mutedText
                                        }
                                    }

                                    Rectangle {
                                        Layout.preferredWidth: 18
                                        Layout.preferredHeight: 18
                                        radius: 4
                                        color: win.formStretch ? theme.accent : "transparent"
                                        border.width: 1.5
                                        border.color: win.formStretch ? theme.accent : win.hairline

                                        VectorIcon {
                                            anchors.centerIn: parent
                                            visible: win.formStretch
                                            pathData: win.icons.check
                                            iconColor: theme.accentForeground
                                            implicitWidth: 12
                                            implicitHeight: 12
                                            strokeWidth: 2.4
                                        }
                                    }
                                }

                                MouseArea {
                                    id: stretchMouse
                                    anchors.fill: parent
                                    hoverEnabled: true
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: win.formStretch = !win.formStretch
                                }
                            }

                            Rectangle {
                                objectName: "defaultRow"
                                visible: backend.tablets.length > 1 || (backend.tablets.length === 1 && win.editingOriginalName === "")
                                Layout.fillWidth: true
                                Layout.preferredHeight: 38
                                radius: win.controlRadius
                                color: defMouse.containsMouse ? win.hoverFill : win.cardBg
                                border.width: 1
                                border.color: win.hairline

                                RowLayout {
                                    anchors.fill: parent
                                    anchors.leftMargin: 12
                                    anchors.rightMargin: 12
                                    spacing: 10

                                    Label {
                                        Layout.fillWidth: true
                                        text: qsTr("Use as default tablet")
                                        font.pixelSize: 12
                                        font.weight: Font.Medium
                                        color: theme.foreground
                                    }

                                    Rectangle {
                                        Layout.preferredWidth: 18
                                        Layout.preferredHeight: 18
                                        radius: 4
                                        color: win.formDefault ? theme.accent : "transparent"
                                        border.width: 1.5
                                        border.color: win.formDefault ? theme.accent : win.hairline

                                        VectorIcon {
                                            anchors.centerIn: parent
                                            visible: win.formDefault
                                            pathData: win.icons.check
                                            iconColor: theme.accentForeground
                                            implicitWidth: 12
                                            implicitHeight: 12
                                            strokeWidth: 2.4
                                        }
                                    }
                                }

                                MouseArea {
                                    id: defMouse
                                    anchors.fill: parent
                                    hoverEnabled: true
                                    cursorShape: Qt.PointingHandCursor
                                    onClicked: win.formDefault = !win.formDefault
                                }
                            }

                            // Test result line
                            Label {
                                objectName: "testResultLabel"
                                Layout.fillWidth: true
                                visible: backend.testMessage !== ""
                                wrapMode: Text.Wrap
                                text: backend.testMessage
                                font.pixelSize: 12
                                color: backend.testing
                                       ? win.mutedText
                                       : (backend.testSuccess ? win.successColor : win.errorColor)
                            }

                            // Flat action row
                            RowLayout {
                                Layout.fillWidth: true
                                Layout.topMargin: 2
                                spacing: 8

                                Rectangle {
                                    objectName: "saveTabletButton"
                                    Layout.preferredHeight: 34
                                    implicitWidth: saveLbl.implicitWidth + 28
                                    radius: win.controlRadius
                                    color: saveMouse.containsMouse ? Qt.lighter(theme.accent, 1.06) : theme.accent

                                    Label {
                                        id: saveLbl
                                        anchors.centerIn: parent
                                        text: qsTr("Save")
                                        font.pixelSize: 13
                                        font.weight: Font.DemiBold
                                        color: theme.accentForeground
                                    }

                                    MouseArea {
                                        id: saveMouse
                                        anchors.fill: parent
                                        hoverEnabled: true
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: win.saveCurrentForm()
                                    }
                                }

                                Rectangle {
                                    objectName: "testConnectionButton"
                                    Layout.preferredHeight: 34
                                    implicitWidth: testLbl.implicitWidth + 24
                                    radius: win.controlRadius
                                    color: testMouse.containsMouse ? win.hoverFill : win.cardBg
                                    border.width: 1
                                    border.color: win.hairline
                                    opacity: backend.testing ? 0.55 : 1.0

                                    Label {
                                        id: testLbl
                                        anchors.centerIn: parent
                                        text: backend.testing ? qsTr("Testing...") : qsTr("Test Connection")
                                        font.pixelSize: 12
                                        font.weight: Font.Medium
                                        color: theme.foreground
                                    }

                                    MouseArea {
                                        id: testMouse
                                        anchors.fill: parent
                                        hoverEnabled: true
                                        enabled: !backend.testing
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: {
                                            const parsedPort = parseInt(portField.text, 10)
                                            backend.testTabletConnection(
                                                win.formMode,
                                                hostField.text,
                                                tcpField.text,
                                                isNaN(parsedPort) ? 2002 : parsedPort
                                            )
                                        }
                                    }
                                }

                                Item { Layout.fillWidth: true }

                                Rectangle {
                                    objectName: "deleteTabletButton"
                                    visible: win.editingOriginalName !== ""
                                    Layout.preferredHeight: 34
                                    implicitWidth: delLbl.implicitWidth + 20
                                    radius: win.controlRadius
                                    color: delMouse.containsMouse ? Qt.alpha(win.errorColor, 0.14) : "transparent"

                                    Label {
                                        id: delLbl
                                        anchors.centerIn: parent
                                        text: qsTr("Remove")
                                        font.pixelSize: 12
                                        font.weight: Font.Medium
                                        color: win.errorColor
                                    }

                                    MouseArea {
                                        id: delMouse
                                        anchors.fill: parent
                                        hoverEnabled: true
                                        cursorShape: Qt.PointingHandCursor
                                        onClicked: {
                                            backend.deleteTablet(win.editingOriginalName)
                                            win.syncFormSelection()
                                        }
                                    }
                                }
                            }

                            Label {
                                Layout.fillWidth: true
                                Layout.topMargin: 4
                                elide: Text.ElideMiddle
                                text: qsTr("Config: %1").arg(backend.configFilePath)
                                font.family: "monospace"
                                font.pixelSize: 11
                                color: win.mutedText
                            }
                        }
                    }
                }
            }

            // Bottom feedback strip (only visible when there's a message)
            Rectangle {
                Layout.fillWidth: true
                Layout.preferredHeight: backend.feedbackMessage !== "" ? 32 : 0
                visible: backend.feedbackMessage !== ""
                color: backend.feedbackIsError
                       ? Qt.alpha(win.errorColor, 0.14)
                       : win.chromeBg

                Rectangle {
                    anchors.left: parent.left
                    anchors.right: parent.right
                    anchors.top: parent.top
                    height: 1
                    color: win.hairline
                }

                RowLayout {
                    anchors.fill: parent
                    anchors.leftMargin: 14
                    anchors.rightMargin: 10

                    Label {
                        objectName: "feedbackLabel"
                        Layout.fillWidth: true
                        elide: Text.ElideRight
                        text: backend.feedbackMessage
                        font.pixelSize: 12
                        color: backend.feedbackIsError ? win.errorColor : theme.foreground
                    }

                    Label {
                        text: "×"
                        font.pixelSize: 15
                        color: win.mutedText
                        MouseArea {
                            anchors.fill: parent
                            anchors.margins: -6
                            cursorShape: Qt.PointingHandCursor
                            onClicked: backend.clearFeedback()
                        }
                    }
                }
            }
        }

        // Flat single-Rectangle shortcuts overlay (matches rmHub & Sketch)
        Rectangle {
            id: helpOverlay
            objectName: "help"
            anchors.fill: parent
            visible: win.helpVisible
            color: Qt.alpha("#000000", 0.45)
            z: 100

            MouseArea {
                anchors.fill: parent
                onClicked: win.helpVisible = false
            }

            Rectangle {
                anchors.centerIn: parent
                width: Math.min(parent.width - 48, 360)
                implicitHeight: helpCol.implicitHeight + 36
                radius: win.cardRadius
                color: theme.background
                border.width: 1
                border.color: win.hairline

                MouseArea { anchors.fill: parent }

                ColumnLayout {
                    id: helpCol
                    anchors.fill: parent
                    anchors.margins: 18
                    spacing: 10

                    Label {
                        text: qsTr("Shortcuts")
                        font.pixelSize: 15
                        font.weight: Font.DemiBold
                        color: theme.foreground
                    }

                    Repeater {
                        model: [
                            { key: "1 / 2", label: qsTr("Switch between Target and Settings") },
                            { key: "D", label: qsTr("Map to whole desktop") },
                            { key: "P", label: qsTr("Pick region on screen") },
                            { key: "↑ / ↓", label: qsTr("Select an open window") },
                            { key: "Enter", label: qsTr("Lock to selected window") },
                            { key: "S", label: qsTr("Stop active connection") },
                            { key: "R", label: qsTr("Refresh open windows") },
                            { key: "Esc / Q", label: qsTr("Close window (keeps Pad Mode running)") }
                        ]

                        RowLayout {
                            required property var modelData
                            Layout.fillWidth: true
                            spacing: 10

                            Label {
                                Layout.preferredWidth: 64
                                text: modelData.key
                                font.family: "monospace"
                                font.pixelSize: 11
                                font.weight: Font.DemiBold
                                color: theme.accent
                            }
                            Label {
                                Layout.fillWidth: true
                                wrapMode: Text.Wrap
                                text: modelData.label
                                font.pixelSize: 12
                                color: theme.foreground
                            }
                        }
                    }
                }
            }
        }
    }
}
