import QtQuick
import Quickshell
import Quickshell.Io
import qs.Commons
import qs.Commons as Commons
import qs.Ui

BarWidget {
  id: root
  moduleName: "jadon.rmpad"
  implicitWidth: button.implicitWidth
  implicitHeight: button.implicitHeight

  property bool padRunning: false
  property bool padConnected: false
  property string padTablet: ""
  property string padTarget: ""
  property bool popupOpen: false
  property bool statusVerified: false

  readonly property string runtimeRoot: {
    var xdg = String(Quickshell.env("XDG_RUNTIME_DIR") || "").trim()
    if (xdg !== "") return xdg + "/rmpad"
    var home = String(Quickshell.env("HOME") || "").trim()
    return home + "/.local/state/rmpad"
  }
  readonly property string statePath: runtimeRoot + "/state.json"

  function close() { popupOpen = false }

  // Strip angle brackets and control characters before passing dynamic text
  // into shared tooltip components whose Text format the plugin cannot set.
  function plain(value) {
    return String(value || "").replace(/[<>&\r\n\t]/g, " ").replace(/\s+/g, " ").trim().slice(0, 120)
  }

  function applyStateJson(raw) {
    var text = String(raw || "").trim()
    if (text === "") return
    try {
      var data = JSON.parse(text)
      if (!data || typeof data !== "object") return
      root.padRunning = Boolean(data.running)
      root.padConnected = root.padRunning && Boolean(data.connected)
      root.padTablet = plain(data.tablet_name)
      root.padTarget = plain(data.target_label)
    } catch (e) {}
  }

  function refreshStatus() {
    if (!statusProc.running) statusProc.running = true
  }

  function runCli(args) {
    if (!root.bar) return
    var bin = "$HOME/.local/bin/rmpad"
    var cmd = "if command -v rmpad >/dev/null 2>&1; then rmpad " + args + "; elif [ -x \"" + bin + "\" ]; then \"" + bin + "\" " + args + "; fi"
    root.bar.run("bash -lc '" + cmd + "'")
  }

  function openApp() {
    if (!root.bar) return
    var bin = "$HOME/.local/bin/rmpad-gui"
    var cmd = "if command -v rmpad-gui >/dev/null 2>&1; then rmpad-gui; elif [ -x \"" + bin + "\" ]; then \"" + bin + "\"; fi"
    root.bar.run("bash -lc '" + cmd + "'")
  }

  Translations { id: strings; directory: Qt.resolvedUrl("i18n") }

  FileView {
    id: stateFile
    path: root.statePath
    watchChanges: true
    printErrors: false
    onFileChanged: reload()
    onLoaded: {
      root.applyStateJson(text())
      if (root.padRunning && !root.statusVerified) {
        root.statusVerified = true
        root.refreshStatus()
      }
    }
  }

  // Watching the runtime directory catches atomic renames of state.json as
  // well as the first session creating state.json after the shell started.
  FileView {
    path: root.runtimeRoot
    watchChanges: true
    printErrors: false
    onFileChanged: stateFile.reload()
  }

  Process {
    id: statusProc
    command: ["bash", "-lc", "if command -v rmpad >/dev/null 2>&1; then rmpad status -json; elif [ -x \"$HOME/.local/bin/rmpad\" ]; then \"$HOME/.local/bin/rmpad\" status -json; fi"]
    stdout: StdioCollector {
      onStreamFinished: root.applyStateJson(this.text)
    }
  }

  WidgetButton {
    id: button
    anchors.fill: parent
    bar: root.bar
    // Nerd Font Material Design pen glyph (md-pen, U+F03EA).
    text: "󰏪"
    active: root.padRunning
    activeColor: root.padConnected ? Commons.Color.accent : (root.bar ? root.bar.urgent : Commons.Color.urgent)
    dimmed: !root.padRunning
    tooltipText: {
      if (root.padConnected) {
        if (root.padTarget !== "")
          return strings.t("tooltip.connectedTarget").arg(root.padTablet || "reMarkable").arg(root.padTarget)
        return strings.t("tooltip.connected").arg(root.padTablet || "reMarkable")
      }
      if (root.padRunning)
        return strings.t("tooltip.waiting").arg(root.padTablet || "reMarkable")
      return strings.t("tooltip.idle")
    }
    onPressed: function(mouseButton) {
      if (mouseButton === Qt.RightButton) {
        root.popupOpen = false
        root.openApp()
      } else {
        root.popupOpen = !root.popupOpen
        if (root.popupOpen) root.refreshStatus()
      }
    }
  }

  PopupCard {
    id: popup
    anchorItem: root
    bar: root.bar
    owner: root
    open: root.popupOpen
    contentWidth: popup.fittedContentWidth(Style.space(250))
    contentHeight: popup.fittedContentHeight(column.implicitHeight)

    Column {
      id: column
      width: parent.width
      spacing: Style.space(4)

      Column {
        width: parent.width
        spacing: Style.space(2)
        leftPadding: Style.spacing.controlPaddingX
        rightPadding: Style.spacing.controlPaddingX
        topPadding: Style.space(2)
        bottomPadding: Style.space(4)

        Text {
          width: parent.width - parent.leftPadding - parent.rightPadding
          textFormat: Text.PlainText
          text: strings.t("title")
          color: Commons.Color.popups.text
          font.family: Style.font.family
          font.pixelSize: Style.font.subtitle
          font.bold: true
          elide: Text.ElideRight
        }

        Text {
          width: parent.width - parent.leftPadding - parent.rightPadding
          textFormat: Text.PlainText
          text: root.padConnected
                ? strings.t("status.connected").arg(root.padTablet || "reMarkable")
                : (root.padRunning
                   ? strings.t("status.waiting").arg(root.padTablet || "reMarkable")
                   : strings.t("status.stopped"))
          color: root.padConnected ? Commons.Color.accent : Commons.Color.popups.text
          opacity: root.padConnected ? 1.0 : 0.72
          font.family: Style.font.family
          font.pixelSize: Style.font.caption
          elide: Text.ElideRight
        }

        Text {
          visible: root.padRunning && root.padTarget !== ""
          width: parent.width - parent.leftPadding - parent.rightPadding
          textFormat: Text.PlainText
          text: strings.t("status.target").arg(root.padTarget)
          color: Commons.Color.popups.text
          opacity: 0.72
          font.family: Style.font.family
          font.pixelSize: Style.font.caption
          elide: Text.ElideRight
        }
      }

      PanelSeparator {
        width: parent.width
      }

      PopupMenuRow {
        text: root.padRunning ? strings.t("action.switchPick") : strings.t("action.pick")
        onTriggered: {
          root.popupOpen = false
          root.runCli("start -pick")
        }
      }

      PopupMenuRow {
        text: strings.t("action.desktop")
        onTriggered: {
          root.popupOpen = false
          root.runCli("start -desktop")
        }
      }

      PopupMenuRow {
        visible: root.padRunning
        text: strings.t("action.stop")
        onTriggered: {
          root.popupOpen = false
          root.runCli("stop")
        }
      }

      PanelSeparator {
        width: parent.width
      }

      PopupMenuRow {
        text: strings.t("action.openApp")
        onTriggered: {
          root.popupOpen = false
          root.openApp()
        }
      }
    }
  }
}
