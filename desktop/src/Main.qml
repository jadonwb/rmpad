import QtQuick
import QtQuick.Controls
import QtQuick.Controls.Material
import QtQuick.Layouts

ApplicationWindow {
    id: win
    width: 720
    height: 580
    minimumWidth: 540
    minimumHeight: 460
    visible: true
    title: "reMarkable Pad"
    color: theme.background

    Material.theme: theme.light ? Material.Light : Material.Dark
    Material.accent: theme.accent
    Material.background: theme.background
    Material.foreground: theme.foreground

    readonly property bool rightToLeft: Qt.application.layoutDirection === Qt.RightToLeft
    // 0 = Target selection tab, 1 = Settings tab.
    // Open straight to Settings when no reMarkable is configured yet.
    property int activeTab: backend.hasConfiguredTablet ? 0 : 1
    onActiveTabChanged: {
        if (activeTab === 0)
            win.contentItem.forceActiveFocus()
    }

    // Settings editor state (kept in QML until the user clicks Save).
    property string editingOriginalName: ""
    property string formMode: "ssh"
    property bool formStretch: false
    property bool formDefault: true
    property string formOrientation: "auto"

    readonly property var orientationValues: ["auto", "portrait", "landscape", "landscape-ccw", "portrait-flipped"]
    readonly property var orientationLabels: [
        qsTr("Auto (follow tablet)"),
        qsTr("Portrait"),
        qsTr("Landscape"),
        qsTr("Landscape CCW"),
        qsTr("Portrait flipped")
    ]

    readonly property color surfaceColor: theme.colors.lighter_background || (theme.light ? "#F3F4F6" : "#22252E")
    readonly property color subtleBorder: theme.colors.selection || (theme.light ? "#D4D7DF" : "#343948")
    readonly property color mutedText: theme.colors.dark_foreground || (theme.light ? "#596070" : "#9AA3B5")
    readonly property color successColor: theme.colors.green || "#3FB950"
    readonly property color errorColor: theme.colors.red || "#F85149"
    readonly property color warnColor: theme.colors.yellow || "#D29922"

    readonly property bool typing: (activeFocusItem instanceof TextInput)
                                   || (activeFocusItem instanceof TextEdit)
                                   || helpPopup.opened

    function loadTabletIntoForm(tablet) {
        editingOriginalName = tablet.name || ""
        nameField.text = tablet.name || ""
        formMode = tablet.mode === "tcp" ? "tcp" : "ssh"
        hostField.text = tablet.host || ""
        tcpField.text = tablet.tcp || ""
        portField.text = String(tablet.port || 2002)
        formOrientation = tablet.orientation || "auto"
        formStretch = Boolean(tablet.stretch)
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
        formOrientation = "auto"
        formStretch = false
        formDefault = !backend.hasConfiguredTablet
        backend.clearTestMessage()
        if (activeTab === 1)
            nameField.forceActiveFocus()
    }

    function syncFormSelection() {
        if (backend.tablets.length === 0) {
            if (editingOriginalName !== "" || nameField.text === "")
                startNewTabletForm()
            return
        }
        // Keep current edited tablet if it still exists, otherwise load default/first.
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
    }

    Shortcut { sequence: "1"; enabled: !win.typing; onActivated: win.activeTab = 0 }
    Shortcut { sequence: "2"; enabled: !win.typing; onActivated: win.activeTab = 1 }
    Shortcut { sequence: "P"; enabled: !win.typing && win.activeTab === 0 && backend.hasConfiguredTablet && !backend.busy; onActivated: backend.startPick() }
    Shortcut { sequence: "D"; enabled: !win.typing && win.activeTab === 0 && backend.hasConfiguredTablet && !backend.busy; onActivated: backend.startDesktop() }
    Shortcut { sequence: "S"; enabled: !win.typing && backend.running && !backend.busy; onActivated: backend.stopSession() }
    Shortcut { sequence: "R"; enabled: !win.typing && win.activeTab === 0; onActivated: { backend.refreshWindows(); backend.refreshStatus() } }
    Shortcut { sequence: "?"; enabled: !win.typing; onActivated: helpPopup.open() }
    Shortcut { sequence: "Q"; enabled: !win.typing; onActivated: Qt.quit() }
    Shortcut { sequence: "Ctrl+Q"; onActivated: Qt.quit() }

    Item {
        anchors.fill: parent
        LayoutMirroring.enabled: win.rightToLeft
        LayoutMirroring.childrenInherit: true

        ColumnLayout {
            anchors.fill: parent
            spacing: 0

            // Header bar with live status pill and Target / Settings switcher.
            Rectangle {
                Layout.fillWidth: true
                Layout.preferredHeight: 56
                color: win.surfaceColor

                RowLayout {
                    anchors.fill: parent
                    anchors.leftMargin: 18
                    anchors.rightMargin: 14
                    spacing: 12

                    Label {
                        text: "reMarkable Pad"
                        font.pixelSize: 16
                        font.weight: Font.DemiBold
                        color: theme.foreground
                    }

                    // Live connection badge
                    Rectangle {
                        objectName: "statusPill"
                        Layout.preferredHeight: 24
                        implicitWidth: statusRow.implicitWidth + 16
                        radius: Math.min(12, Math.max(4, theme.radius))
                        color: backend.connected
                               ? Qt.rgba(win.successColor.r, win.successColor.g, win.successColor.b, 0.18)
                               : (backend.running
                                  ? Qt.rgba(win.warnColor.r, win.warnColor.g, win.warnColor.b, 0.18)
                                  : Qt.rgba(win.mutedText.r, win.mutedText.g, win.mutedText.b, 0.14))

                        RowLayout {
                            id: statusRow
                            anchors.centerIn: parent
                            spacing: 6

                            Rectangle {
                                Layout.preferredWidth: 7
                                Layout.preferredHeight: 7
                                radius: 3.5
                                color: backend.connected
                                       ? win.successColor
                                       : (backend.running ? win.warnColor : win.mutedText)
                            }

                            Label {
                                text: backend.connected
                                      ? qsTr("Connected")
                                      : (backend.running ? qsTr("Waiting for tablet") : qsTr("Stopped"))
                                font.pixelSize: 12
                                font.weight: Font.Medium
                                color: backend.connected
                                       ? win.successColor
                                       : (backend.running ? win.warnColor : win.mutedText)
                            }
                        }
                    }

                    Item { Layout.fillWidth: true }

                    // Segmented tab switcher
                    Rectangle {
                        Layout.preferredHeight: 36
                        implicitWidth: tabRow.implicitWidth + 8
                        radius: Math.min(6, theme.radius)
                        color: theme.background
                        border.color: win.subtleBorder
                        border.width: 1

                        RowLayout {
                            id: tabRow
                            anchors.centerIn: parent
                            spacing: 4

                            Button {
                                objectName: "targetTabButton"
                                flat: win.activeTab !== 0
                                highlighted: win.activeTab === 0
                                Layout.preferredHeight: 28
                                topInset: 0
                                bottomInset: 0
                                leftPadding: 14
                                rightPadding: 14
                                topPadding: 0
                                bottomPadding: 0
                                Material.roundedScale: theme.radius
                                onClicked: {
                                    win.activeTab = 0
                                    backend.refreshWindows()
                                }
                                contentItem: Label {
                                    text: qsTr("Target")
                                    horizontalAlignment: Text.AlignHCenter
                                    verticalAlignment: Text.AlignVCenter
                                    font.pixelSize: 13
                                    font.weight: win.activeTab === 0 ? Font.DemiBold : Font.Normal
                                    color: win.activeTab === 0 ? theme.accentForeground : theme.foreground
                                }
                            }

                            Button {
                                objectName: "settingsTabButton"
                                flat: win.activeTab !== 1
                                highlighted: win.activeTab === 1
                                Layout.preferredHeight: 28
                                topInset: 0
                                bottomInset: 0
                                leftPadding: 14
                                rightPadding: 14
                                topPadding: 0
                                bottomPadding: 0
                                Material.roundedScale: theme.radius
                                onClicked: win.activeTab = 1
                                contentItem: Label {
                                    text: qsTr("Settings")
                                    horizontalAlignment: Text.AlignHCenter
                                    verticalAlignment: Text.AlignVCenter
                                    font.pixelSize: 13
                                    font.weight: win.activeTab === 1 ? Font.DemiBold : Font.Normal
                                    color: win.activeTab === 1 ? theme.accentForeground : theme.foreground
                                }
                            }
                        }
                    }

                    ToolButton {
                        objectName: "helpButton"
                        text: "?"
                        font.pixelSize: 14
                        font.weight: Font.DemiBold
                        Material.roundedScale: theme.radius
                        onClicked: helpPopup.open()
                    }
                }

                Rectangle {
                    anchors.left: parent.left
                    anchors.right: parent.right
                    anchors.bottom: parent.bottom
                    height: 1
                    color: win.subtleBorder
                }
            }

            // Main content area: Target selection (0) or Settings (1).
            StackLayout {
                objectName: "tabStack"
                Layout.fillWidth: true
                Layout.fillHeight: true
                currentIndex: win.activeTab

                // PAGE 0: TARGET SELECTION
                Item {
                    // Empty state when no reMarkable has been configured yet.
                    ColumnLayout {
                        objectName: "unconfiguredNotice"
                        anchors.centerIn: parent
                        width: Math.min(parent.width - 64, 420)
                        spacing: 14
                        visible: !backend.hasConfiguredTablet

                        Label {
                            Layout.fillWidth: true
                            horizontalAlignment: Text.AlignHCenter
                            wrapMode: Text.Wrap
                            text: qsTr("Configure a reMarkable to connect to first")
                            font.pixelSize: 19
                            font.weight: Font.DemiBold
                            color: theme.foreground
                        }

                        Label {
                            Layout.fillWidth: true
                            horizontalAlignment: Text.AlignHCenter
                            wrapMode: Text.Wrap
                            text: qsTr("Add your tablet's SSH host or TCP address in Settings. The same configuration file is shared with the rmpad CLI.")
                            font.pixelSize: 13
                            color: win.mutedText
                        }

                        Button {
                            objectName: "goToSettingsButton"
                            Layout.alignment: Qt.AlignHCenter
                            Layout.topMargin: 6
                            highlighted: true
                            Material.roundedScale: theme.radius
                            onClicked: win.activeTab = 1
                            contentItem: Label {
                                text: qsTr("Open Settings")
                                horizontalAlignment: Text.AlignHCenter
                                verticalAlignment: Text.AlignVCenter
                                color: theme.accentForeground
                                font.weight: Font.DemiBold
                            }
                        }
                    }

                    // Target controls when at least one tablet is configured.
                    ColumnLayout {
                        objectName: "targetControls"
                        anchors.fill: parent
                        anchors.margins: 20
                        spacing: 16
                        visible: backend.hasConfiguredTablet

                        // Active connection banner (visible while rmpad daemon is running).
                        Rectangle {
                            objectName: "activeSessionBanner"
                            Layout.fillWidth: true
                            visible: backend.running
                            implicitHeight: bannerRow.implicitHeight + 24
                            radius: Math.min(8, theme.radius)
                            color: win.surfaceColor
                            border.color: backend.connected ? win.successColor : win.warnColor
                            border.width: 1

                            RowLayout {
                                id: bannerRow
                                anchors.fill: parent
                                anchors.margins: 12
                                spacing: 12

                                ColumnLayout {
                                    Layout.fillWidth: true
                                    spacing: 3

                                    Label {
                                        Layout.fillWidth: true
                                        elide: Text.ElideRight
                                        text: backend.connected
                                              ? qsTr("Active on %1").arg(backend.activeTablet)
                                              : qsTr("Waiting for Pad Mode on %1").arg(backend.activeTablet)
                                        font.pixelSize: 14
                                        font.weight: Font.DemiBold
                                        color: theme.foreground
                                    }

                                    Label {
                                        Layout.fillWidth: true
                                        elide: Text.ElideRight
                                        text: backend.mappedRect !== ""
                                              ? qsTr("Target: %1 (%2)").arg(backend.targetLabel).arg(backend.mappedRect)
                                              : qsTr("Target: %1").arg(backend.targetLabel)
                                        font.pixelSize: 12
                                        color: win.mutedText
                                    }

                                    Label {
                                        Layout.fillWidth: true
                                        wrapMode: Text.Wrap
                                        text: qsTr("Closing this window keeps the connection running in the background.")
                                        font.pixelSize: 11
                                        color: win.mutedText
                                    }
                                }

                                Button {
                                    objectName: "stopButton"
                                    enabled: !backend.busy
                                    leftPadding: 18
                                    rightPadding: 18
                                    Material.roundedScale: theme.radius
                                    onClicked: backend.stopSession()
                                    contentItem: Label {
                                        text: qsTr("Stop")
                                        horizontalAlignment: Text.AlignHCenter
                                        verticalAlignment: Text.AlignVCenter
                                        color: win.errorColor
                                        font.weight: Font.DemiBold
                                    }
                                }
                            }
                        }

                        // Tablet selector row
                        RowLayout {
                            Layout.fillWidth: true
                            spacing: 10

                            Label {
                                text: qsTr("Tablet")
                                font.pixelSize: 13
                                font.weight: Font.Medium
                                color: win.mutedText
                            }

                            ComboBox {
                                objectName: "tabletSelector"
                                Layout.fillWidth: true
                                Material.roundedScale: theme.radius
                                model: {
                                    let names = []
                                    for (let i = 0; i < backend.tablets.length; ++i)
                                        names.push(backend.tablets[i].name)
                                    return names
                                }
                                currentIndex: {
                                    for (let i = 0; i < backend.tablets.length; ++i) {
                                        if (backend.tablets[i].name === backend.selectedTablet)
                                            return i
                                    }
                                    return 0
                                }
                                onActivated: function(idx) {
                                    if (idx >= 0 && idx < backend.tablets.length)
                                        backend.selectedTablet = backend.tablets[idx].name
                                }
                            }
                        }

                        // Primary target mode buttons
                        ColumnLayout {
                            Layout.fillWidth: true
                            spacing: 8

                            Label {
                                Layout.fillWidth: true
                                text: backend.running ? qsTr("Switch input target") : qsTr("Choose input target")
                                font.pixelSize: 13
                                font.weight: Font.DemiBold
                                color: theme.foreground
                            }

                            RowLayout {
                                Layout.fillWidth: true
                                spacing: 10

                                Button {
                                    objectName: "pickRegionButton"
                                    Layout.fillWidth: true
                                    Layout.preferredHeight: 54
                                    highlighted: true
                                    enabled: !backend.busy && !backend.picking
                                    Material.roundedScale: theme.radius
                                    onClicked: backend.startPick()

                                    contentItem: ColumnLayout {
                                        spacing: 2
                                        Label {
                                            Layout.fillWidth: true
                                            horizontalAlignment: Text.AlignHCenter
                                            text: qsTr("Pick Region or Window")
                                            font.pixelSize: 14
                                            font.weight: Font.DemiBold
                                            color: theme.accentForeground
                                        }
                                        Label {
                                            Layout.fillWidth: true
                                            horizontalAlignment: Text.AlignHCenter
                                            text: qsTr("Drag a region, or click any window or monitor")
                                            font.pixelSize: 11
                                            opacity: 0.85
                                            color: theme.accentForeground
                                            elide: Text.ElideRight
                                        }
                                    }
                                }

                                Button {
                                    objectName: "wholeDesktopButton"
                                    Layout.preferredWidth: 185
                                    Layout.preferredHeight: 54
                                    enabled: !backend.busy && !backend.picking
                                    Material.roundedScale: theme.radius
                                    onClicked: backend.startDesktop()

                                    contentItem: ColumnLayout {
                                        spacing: 2
                                        Label {
                                            Layout.fillWidth: true
                                            horizontalAlignment: Text.AlignHCenter
                                            text: qsTr("Whole Desktop")
                                            font.pixelSize: 14
                                            font.weight: Font.DemiBold
                                            color: theme.foreground
                                        }
                                        Label {
                                            Layout.fillWidth: true
                                            horizontalAlignment: Text.AlignHCenter
                                            text: qsTr("Full display area")
                                            font.pixelSize: 11
                                            color: win.mutedText
                                        }
                                    }
                                }
                            }
                        }

                        // Open Hyprland windows list for direct app locking
                        ColumnLayout {
                            Layout.fillWidth: true
                            Layout.fillHeight: true
                            spacing: 8

                            RowLayout {
                                Layout.fillWidth: true
                                Label {
                                    text: qsTr("Or lock directly to an open window")
                                    font.pixelSize: 13
                                    font.weight: Font.Medium
                                    color: win.mutedText
                                }
                                Item { Layout.fillWidth: true }
                                Button {
                                    objectName: "refreshWindowsButton"
                                    flat: true
                                    Layout.preferredHeight: 28
                                    Material.roundedScale: theme.radius
                                    onClicked: {
                                        backend.refreshWindows()
                                        backend.refreshStatus()
                                    }
                                    contentItem: Label {
                                        text: qsTr("Refresh")
                                        font.pixelSize: 12
                                        color: theme.accent
                                        verticalAlignment: Text.AlignVCenter
                                    }
                                }
                            }

                            Rectangle {
                                Layout.fillWidth: true
                                Layout.fillHeight: true
                                radius: Math.min(6, theme.radius)
                                color: win.surfaceColor
                                border.color: win.subtleBorder
                                border.width: 1

                                ListView {
                                    id: windowList
                                    objectName: "windowList"
                                    anchors.fill: parent
                                    anchors.margins: 6
                                    clip: true
                                    spacing: 4
                                    model: backend.windows

                                    delegate: Rectangle {
                                        required property var modelData
                                        readonly property bool isActiveTarget: backend.running
                                            && backend.targetKind === "window"
                                            && backend.targetValue === modelData.address

                                        width: windowList.width
                                        height: 44
                                        radius: Math.min(4, theme.radius)
                                        color: isActiveTarget
                                               ? Qt.rgba(theme.accent.r, theme.accent.g, theme.accent.b, 0.16)
                                               : (winMouse.containsMouse ? win.subtleBorder : "transparent")

                                        RowLayout {
                                            anchors.fill: parent
                                            anchors.leftMargin: 12
                                            anchors.rightMargin: 12
                                            spacing: 10

                                            ColumnLayout {
                                                Layout.fillWidth: true
                                                spacing: 1

                                                Label {
                                                    Layout.fillWidth: true
                                                    elide: Text.ElideRight
                                                    text: modelData.title !== "" ? modelData.title : modelData.className
                                                    font.pixelSize: 13
                                                    font.weight: isActiveTarget ? Font.DemiBold : Font.Normal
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

                                            Label {
                                                visible: isActiveTarget
                                                text: qsTr("Active")
                                                font.pixelSize: 11
                                                font.weight: Font.DemiBold
                                                color: theme.accent
                                            }
                                        }

                                        MouseArea {
                                            id: winMouse
                                            anchors.fill: parent
                                            hoverEnabled: true
                                            enabled: !backend.busy && !backend.picking
                                            cursorShape: Qt.PointingHandCursor
                                            onClicked: backend.startWindow(modelData.address)
                                        }
                                    }
                                }

                                Label {
                                    anchors.centerIn: parent
                                    visible: windowList.count === 0
                                    text: qsTr("No open windows detected")
                                    font.pixelSize: 13
                                    color: win.mutedText
                                }
                            }
                        }
                    }
                }

                // PAGE 1: SETTINGS (edits ~/.config/rmpad/config.json directly)
                Item {
                    RowLayout {
                        anchors.fill: parent
                        spacing: 0

                        // Left column: saved tablets list
                        Rectangle {
                            Layout.preferredWidth: 210
                            Layout.fillHeight: true
                            color: win.surfaceColor

                            ColumnLayout {
                                anchors.fill: parent
                                anchors.margins: 12
                                spacing: 8

                                RowLayout {
                                    Layout.fillWidth: true
                                    Label {
                                        text: qsTr("Tablets")
                                        font.pixelSize: 13
                                        font.weight: Font.DemiBold
                                        color: theme.foreground
                                    }
                                    Item { Layout.fillWidth: true }
                                    Button {
                                        objectName: "addTabletButton"
                                        flat: true
                                        Layout.preferredHeight: 28
                                        Material.roundedScale: theme.radius
                                        onClicked: win.startNewTabletForm()
                                        contentItem: Label {
                                            text: qsTr("+ Add")
                                            font.pixelSize: 12
                                            font.weight: Font.DemiBold
                                            color: theme.accent
                                            verticalAlignment: Text.AlignVCenter
                                        }
                                    }
                                }

                                ListView {
                                    id: tabletList
                                    objectName: "tabletList"
                                    Layout.fillWidth: true
                                    Layout.fillHeight: true
                                    visible: backend.tablets.length > 0
                                    clip: true
                                    spacing: 4
                                    model: backend.tablets

                                    delegate: Rectangle {
                                        required property var modelData
                                        readonly property bool selected: modelData.name === win.editingOriginalName
                                        width: tabletList.width
                                        height: 50
                                        radius: Math.min(4, theme.radius)
                                        color: selected
                                               ? Qt.rgba(theme.accent.r, theme.accent.g, theme.accent.b, 0.16)
                                               : (tabMouse.containsMouse ? win.subtleBorder : "transparent")

                                        ColumnLayout {
                                            anchors.fill: parent
                                            anchors.leftMargin: 10
                                            anchors.rightMargin: 10
                                            anchors.topMargin: 6
                                            anchors.bottomMargin: 6
                                            spacing: 2

                                            RowLayout {
                                                Layout.fillWidth: true
                                                spacing: 6
                                                Label {
                                                    Layout.fillWidth: true
                                                    elide: Text.ElideRight
                                                    text: modelData.name
                                                    font.pixelSize: 13
                                                    font.weight: Font.Medium
                                                    color: theme.foreground
                                                }
                                                Label {
                                                    visible: Boolean(modelData.isDefault)
                                                    text: qsTr("Default")
                                                    font.pixelSize: 10
                                                    font.weight: Font.DemiBold
                                                    color: theme.accent
                                                }
                                            }

                                            Label {
                                                Layout.fillWidth: true
                                                elide: Text.ElideRight
                                                text: modelData.mode === "tcp" ? modelData.tcp : modelData.host
                                                font.pixelSize: 11
                                                color: win.mutedText
                                            }
                                        }

                                        MouseArea {
                                            id: tabMouse
                                            anchors.fill: parent
                                            hoverEnabled: true
                                            cursorShape: Qt.PointingHandCursor
                                            onClicked: win.loadTabletIntoForm(modelData)
                                        }
                                    }
                                }

                                Label {
                                    Layout.fillWidth: true
                                    Layout.topMargin: 8
                                    visible: backend.tablets.length === 0
                                    wrapMode: Text.Wrap
                                    text: qsTr("No reMarkable saved yet. Fill in the details on the right and click Save.")
                                    font.pixelSize: 12
                                    color: win.mutedText
                                }

                                Item {
                                    Layout.fillHeight: true
                                    visible: backend.tablets.length === 0
                                }
                            }

                            Rectangle {
                                anchors.top: parent.top
                                anchors.bottom: parent.bottom
                                anchors.right: parent.right
                                width: 1
                                color: win.subtleBorder
                            }
                        }

                        // Right column: tablet form
                        Flickable {
                            Layout.fillWidth: true
                            Layout.fillHeight: true
                            clip: true
                            contentWidth: width
                            contentHeight: formCol.implicitHeight + 40

                            ColumnLayout {
                                id: formCol
                                x: 24
                                y: 16
                                width: parent.width - 48
                                spacing: 10

                                Label {
                                    Layout.fillWidth: true
                                    text: win.editingOriginalName === ""
                                          ? qsTr("Add reMarkable")
                                          : qsTr("Edit %1").arg(win.editingOriginalName)
                                    font.pixelSize: 17
                                    font.weight: Font.DemiBold
                                    color: theme.foreground
                                }

                                TextField {
                                    id: nameField
                                    objectName: "nameField"
                                    Layout.fillWidth: true
                                    placeholderText: qsTr("Name (e.g. Paper Pro)")
                                    Material.roundedScale: theme.radius
                                }

                                // Transport mode selector
                                RowLayout {
                                    Layout.fillWidth: true
                                    spacing: 8

                                    Label {
                                        text: qsTr("Connection")
                                        font.pixelSize: 13
                                        color: win.mutedText
                                    }
                                    Item { Layout.fillWidth: true }

                                    Button {
                                        objectName: "sshModeButton"
                                        flat: win.formMode !== "ssh"
                                        highlighted: win.formMode === "ssh"
                                        Layout.preferredHeight: 30
                                        topInset: 0
                                        bottomInset: 0
                                        leftPadding: 14
                                        rightPadding: 14
                                        Material.roundedScale: theme.radius
                                        onClicked: win.formMode = "ssh"
                                        contentItem: Label {
                                            text: qsTr("SSH Tunnel")
                                            horizontalAlignment: Text.AlignHCenter
                                            verticalAlignment: Text.AlignVCenter
                                            font.pixelSize: 12
                                            color: win.formMode === "ssh" ? theme.accentForeground : theme.foreground
                                        }
                                    }

                                    Button {
                                        objectName: "tcpModeButton"
                                        flat: win.formMode !== "tcp"
                                        highlighted: win.formMode === "tcp"
                                        Layout.preferredHeight: 30
                                        topInset: 0
                                        bottomInset: 0
                                        leftPadding: 14
                                        rightPadding: 14
                                        Material.roundedScale: theme.radius
                                        onClicked: win.formMode = "tcp"
                                        contentItem: Label {
                                            text: qsTr("Direct TCP")
                                            horizontalAlignment: Text.AlignHCenter
                                            verticalAlignment: Text.AlignVCenter
                                            font.pixelSize: 12
                                            color: win.formMode === "tcp" ? theme.accentForeground : theme.foreground
                                        }
                                    }
                                }

                                // SSH fields
                                RowLayout {
                                    Layout.fillWidth: true
                                    spacing: 10
                                    visible: win.formMode === "ssh"

                                    TextField {
                                        id: hostField
                                        objectName: "hostField"
                                        Layout.fillWidth: true
                                        placeholderText: qsTr("SSH host (e.g. root@10.11.99.1)")
                                        Material.roundedScale: theme.radius
                                    }

                                    TextField {
                                        id: portField
                                        objectName: "portField"
                                        Layout.preferredWidth: 88
                                        placeholderText: qsTr("Port")
                                        inputMethodHints: Qt.ImhDigitsOnly
                                        Material.roundedScale: theme.radius
                                    }
                                }

                                // Direct TCP field
                                TextField {
                                    id: tcpField
                                    objectName: "tcpField"
                                    Layout.fillWidth: true
                                    visible: win.formMode === "tcp"
                                    placeholderText: qsTr("TCP address (e.g. 10.11.99.1:2002)")
                                    Material.roundedScale: theme.radius
                                }

                                // Orientation selector
                                RowLayout {
                                    Layout.fillWidth: true
                                    spacing: 10

                                    Label {
                                        text: qsTr("Orientation")
                                        font.pixelSize: 13
                                        color: win.mutedText
                                    }

                                    ComboBox {
                                        objectName: "orientationBox"
                                        Layout.fillWidth: true
                                        Material.roundedScale: theme.radius
                                        model: win.orientationLabels
                                        currentIndex: Math.max(0, win.orientationValues.indexOf(win.formOrientation))
                                        onActivated: function(idx) {
                                            if (idx >= 0 && idx < win.orientationValues.length)
                                                win.formOrientation = win.orientationValues[idx]
                                        }
                                    }
                                }

                                CheckBox {
                                    objectName: "stretchCheck"
                                    text: qsTr("Stretch tablet area to fill target")
                                    checked: win.formStretch
                                    onToggled: win.formStretch = checked
                                }

                                CheckBox {
                                    objectName: "defaultCheck"
                                    text: qsTr("Use as default tablet")
                                    checked: win.formDefault
                                    onToggled: win.formDefault = checked
                                }

                                // Test result line
                                Label {
                                    objectName: "testResultLabel"
                                    Layout.fillWidth: true
                                    visible: backend.testMessage !== ""
                                    wrapMode: Text.Wrap
                                    text: backend.testMessage
                                    font.pixelSize: 12
                                    color: backend.testing ? win.mutedText : (backend.testSuccess ? win.successColor : win.errorColor)
                                }

                                // Action buttons
                                RowLayout {
                                    Layout.fillWidth: true
                                    Layout.topMargin: 4
                                    spacing: 10

                                    Button {
                                        objectName: "saveTabletButton"
                                        highlighted: true
                                        leftPadding: 20
                                        rightPadding: 20
                                        Material.roundedScale: theme.radius
                                        onClicked: {
                                            const wasEmpty = !backend.hasConfiguredTablet
                                            const parsedPort = parseInt(portField.text, 10)
                                            const ok = backend.saveTablet(
                                                win.editingOriginalName,
                                                nameField.text,
                                                win.formMode,
                                                hostField.text,
                                                tcpField.text,
                                                isNaN(parsedPort) ? 2002 : parsedPort,
                                                win.formOrientation,
                                                win.formStretch,
                                                win.formDefault
                                            )
                                            if (ok) {
                                                win.editingOriginalName = nameField.text.trim()
                                                if (wasEmpty)
                                                    win.activeTab = 0
                                            }
                                        }
                                        contentItem: Label {
                                            text: qsTr("Save")
                                            horizontalAlignment: Text.AlignHCenter
                                            verticalAlignment: Text.AlignVCenter
                                            font.weight: Font.DemiBold
                                            color: theme.accentForeground
                                        }
                                    }

                                    Button {
                                        objectName: "testConnectionButton"
                                        enabled: !backend.testing
                                        leftPadding: 16
                                        rightPadding: 16
                                        Material.roundedScale: theme.radius
                                        onClicked: {
                                            const parsedPort = parseInt(portField.text, 10)
                                            backend.testTabletConnection(
                                                win.formMode,
                                                hostField.text,
                                                tcpField.text,
                                                isNaN(parsedPort) ? 2002 : parsedPort
                                            )
                                        }
                                        contentItem: Label {
                                            text: backend.testing ? qsTr("Testing...") : qsTr("Test Connection")
                                            horizontalAlignment: Text.AlignHCenter
                                            verticalAlignment: Text.AlignVCenter
                                            color: theme.foreground
                                        }
                                    }

                                    Item { Layout.fillWidth: true }

                                    Button {
                                        objectName: "deleteTabletButton"
                                        flat: true
                                        visible: win.editingOriginalName !== ""
                                        Material.roundedScale: theme.radius
                                        onClicked: {
                                            backend.deleteTablet(win.editingOriginalName)
                                            win.syncFormSelection()
                                        }
                                        contentItem: Label {
                                            text: qsTr("Remove")
                                            horizontalAlignment: Text.AlignHCenter
                                            verticalAlignment: Text.AlignVCenter
                                            color: win.errorColor
                                        }
                                    }
                                }

                                Label {
                                    Layout.fillWidth: true
                                    Layout.topMargin: 8
                                    wrapMode: Text.WrapAnywhere
                                    text: qsTr("Config file: %1").arg(backend.configFilePath)
                                    font.pixelSize: 11
                                    color: win.mutedText
                                }
                            }
                        }
                    }
                }
            }

            // Bottom feedback strip (only shown when a status/error message is present).
            Rectangle {
                Layout.fillWidth: true
                Layout.preferredHeight: backend.feedbackMessage !== "" ? 34 : 0
                visible: backend.feedbackMessage !== ""
                color: backend.feedbackIsError
                       ? Qt.rgba(win.errorColor.r, win.errorColor.g, win.errorColor.b, 0.14)
                       : win.surfaceColor

                Rectangle {
                    anchors.left: parent.left
                    anchors.right: parent.right
                    anchors.top: parent.top
                    height: 1
                    color: win.subtleBorder
                }

                RowLayout {
                    anchors.fill: parent
                    anchors.leftMargin: 16
                    anchors.rightMargin: 12

                    Label {
                        objectName: "feedbackLabel"
                        Layout.fillWidth: true
                        elide: Text.ElideRight
                        text: backend.feedbackMessage
                        font.pixelSize: 12
                        color: backend.feedbackIsError ? win.errorColor : theme.foreground
                    }

                    ToolButton {
                        text: "×"
                        font.pixelSize: 14
                        implicitWidth: 28
                        implicitHeight: 28
                        onClicked: backend.clearFeedback()
                    }
                }
            }
        }
    }

    // Keyboard shortcuts popup
    Popup {
        id: helpPopup
        objectName: "help"
        anchors.centerIn: Overlay.overlay
        modal: true
        focus: true
        padding: 22
        Material.roundedScale: theme.radius

        background: Rectangle {
            color: theme.background
            border.color: win.subtleBorder
            border.width: 1
            radius: theme.radius
        }

        contentItem: ColumnLayout {
            implicitWidth: 320
            spacing: 10
            LayoutMirroring.enabled: win.rightToLeft
            LayoutMirroring.childrenInherit: true

            Label {
                text: qsTr("Shortcuts")
                font.pixelSize: 16
                font.weight: Font.DemiBold
                color: theme.foreground
            }

            Repeater {
                model: [
                    { key: "1 / 2", label: qsTr("Switch between Target and Settings") },
                    { key: "P", label: qsTr("Pick window, monitor, or region") },
                    { key: "D", label: qsTr("Map to whole desktop") },
                    { key: "S", label: qsTr("Stop active connection") },
                    { key: "R", label: qsTr("Refresh open windows") },
                    { key: "?", label: qsTr("Show shortcuts") },
                    { key: "Q", label: qsTr("Close window (keeps Pad Mode running)") }
                ]

                RowLayout {
                    required property var modelData
                    Layout.fillWidth: true
                    spacing: 12

                    Label {
                        Layout.preferredWidth: 56
                        text: modelData.key
                        font.family: "monospace"
                        font.pixelSize: 12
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
