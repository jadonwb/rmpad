#include "backend.h"

#include <QCoreApplication>
#include <QDir>
#include <QFile>
#include <QFileInfo>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QSaveFile>
#include <QStandardPaths>
#include <QTimer>
#include <QVariantMap>

namespace {

QString defaultConfigPath() {
    if (const QString env = qEnvironmentVariable("RMPAD_CONFIG").trimmed(); !env.isEmpty())
        return env;
    const QString cfgDir = QStandardPaths::writableLocation(QStandardPaths::GenericConfigLocation);
    return cfgDir + "/rmpad/config.json";
}

QString defaultStatePath() {
    if (const QString env = qEnvironmentVariable("RMPAD_RUNTIME_DIR").trimmed(); !env.isEmpty())
        return env + "/state.json";
    if (const QString xdg = qEnvironmentVariable("XDG_RUNTIME_DIR").trimmed(); !xdg.isEmpty())
        return xdg + "/rmpad/state.json";
    return QDir::homePath() + "/.local/state/rmpad/state.json";
}

QVariantMap normalizeTabletMap(const QJsonObject &obj) {
    QString mode = obj.value("mode").toString("ssh").trimmed().toLower();
    if (mode != "tcp")
        mode = "ssh";
    const QString host = obj.value("host").toString().trimmed();
    const QString tcp = obj.value("tcp").toString().trimmed();
    int port = obj.value("port").toInt(2002);
    if (port <= 0 || port > 65535)
        port = 2002;
    QString orientation = obj.value("orientation").toString("auto").trimmed();
    if (orientation.isEmpty())
        orientation = "auto";
    QString name = obj.value("name").toString().trimmed();
    if (name.isEmpty())
        name = mode == "tcp" ? tcp : host;
    if (name.isEmpty())
        name = "reMarkable";

    QVariantMap m;
    m.insert("name", name);
    m.insert("mode", mode);
    m.insert("host", host);
    m.insert("tcp", tcp);
    m.insert("port", port);
    m.insert("orientation", orientation);
    m.insert("stretch", obj.value("stretch").toBool(false));
    return m;
}

QString firstNonEmptyLine(const QByteArray &bytes) {
    const QString text = QString::fromUtf8(bytes).trimmed();
    const QStringList lines = text.split('\n', Qt::SkipEmptyParts);
    return lines.isEmpty() ? QString() : lines.last().trimmed();
}

} // namespace

Backend::Backend(QObject *parent)
    : QObject(parent),
      m_configPath(defaultConfigPath()),
      m_statePath(defaultStatePath()) {
    init();
}

Backend::Backend(const QString &configPath, const QString &statePath, const QString &cliBinary, QObject *parent)
    : QObject(parent),
      m_configPath(configPath),
      m_statePath(statePath),
      m_cliBinary(cliBinary) {
    init();
}

Backend::~Backend() {
    const QPointer<QProcess> procs[] = {m_actionProc, m_testProc, m_windowsProc, m_statusProc};
    for (const auto &proc : procs) {
        if (proc && proc->state() != QProcess::NotRunning) {
            proc->kill();
            proc->waitForFinished(500);
        }
    }
}

void Backend::init() {
    auto rearmConfig = [this] {
        watchPath(m_configWatcher, m_configPath);
        loadConfigFile();
    };
    connect(&m_configWatcher, &QFileSystemWatcher::fileChanged, this, rearmConfig);
    connect(&m_configWatcher, &QFileSystemWatcher::directoryChanged, this, rearmConfig);

    auto rearmState = [this] {
        watchPath(m_stateWatcher, m_statePath);
        loadStateFile();
    };
    connect(&m_stateWatcher, &QFileSystemWatcher::fileChanged, this, rearmState);
    connect(&m_stateWatcher, &QFileSystemWatcher::directoryChanged, this, rearmState);

    watchPath(m_configWatcher, m_configPath);
    watchPath(m_stateWatcher, m_statePath);

    loadConfigFile();
    loadStateFile();

    // Avoid launching background probes during offscreen screenshot capture
    // unless explicitly driven by user/test actions.
    if (qEnvironmentVariable("OMARCHY_LOOK_SCREENSHOT").isEmpty()) {
        refreshStatus();
        refreshWindows();
    }
}

QString Backend::resolveCliBinary() const {
    if (!m_cliBinary.isEmpty())
        return m_cliBinary;
    if (const QString found = QStandardPaths::findExecutable("rmpad"); !found.isEmpty())
        return found;
    const QStringList candidates = {
        QCoreApplication::applicationDirPath() + "/rmpad",
        QDir::homePath() + "/.local/bin/rmpad",
        "/usr/local/bin/rmpad",
        "/usr/bin/rmpad",
    };
    for (const QString &candidate : candidates) {
        if (QFileInfo::exists(candidate) && QFileInfo(candidate).isExecutable())
            return candidate;
    }
    return {};
}

void Backend::watchPath(QFileSystemWatcher &watcher, const QString &targetPath) {
    if (!watcher.files().isEmpty())
        watcher.removePaths(watcher.files());
    if (!watcher.directories().isEmpty())
        watcher.removePaths(watcher.directories());

    if (QFileInfo::exists(targetPath))
        watcher.addPath(targetPath);

    // Watch the nearest existing ancestor directory so creating the file or
    // its parent folder later wakes the watcher without polling.
    QDir dir = QFileInfo(targetPath).dir();
    while (!dir.exists()) {
        const QString current = dir.absolutePath();
        if (!dir.cdUp() || dir.absolutePath() == current)
            break;
    }
    if (dir.exists())
        watcher.addPath(dir.absolutePath());
}

void Backend::loadConfigFile() {
    QVariantList list;
    QString defName;

    QFile f(m_configPath);
    if (f.open(QIODevice::ReadOnly)) {
        const QJsonDocument doc = QJsonDocument::fromJson(f.readAll());
        if (doc.isObject()) {
            const QJsonObject root = doc.object();
            defName = root.value("default_tablet").toString().trimmed();
            const QJsonArray arr = root.value("tablets").toArray();
            for (const QJsonValue &val : arr) {
                if (val.isObject())
                    list.append(normalizeTabletMap(val.toObject()));
            }
        }
    }

    if (defName.isEmpty() && !list.isEmpty())
        defName = list.first().toMap().value("name").toString();

    for (QVariant &entry : list) {
        QVariantMap map = entry.toMap();
        map.insert("isDefault", map.value("name").toString().compare(defName, Qt::CaseInsensitive) == 0);
        entry = map;
    }

    const bool changed = (list != m_tablets) || (defName != m_defaultTablet);
    m_tablets = list;
    m_defaultTablet = defName;

    // Keep selectedTablet pointed at an existing tablet.
    QString nextSelected = m_selectedTablet;
    auto hasName = [&](const QString &needle) {
        for (const QVariant &v : m_tablets) {
            if (v.toMap().value("name").toString().compare(needle, Qt::CaseInsensitive) == 0)
                return true;
        }
        return false;
    };
    if (!m_activeTablet.isEmpty() && hasName(m_activeTablet))
        nextSelected = m_activeTablet;
    else if (nextSelected.isEmpty() || !hasName(nextSelected))
        nextSelected = m_defaultTablet;

    if (changed)
        emit configChanged();
    if (nextSelected != m_selectedTablet) {
        m_selectedTablet = nextSelected;
        emit selectedTabletChanged();
    }
}

bool Backend::writeConfigFile() {
    const QFileInfo info(m_configPath);
    if (!QDir().mkpath(info.dir().absolutePath())) {
        setFeedback(tr("Could not create config directory"), true);
        return false;
    }

    QJsonArray arr;
    for (const QVariant &entry : m_tablets) {
        const QVariantMap m = entry.toMap();
        QJsonObject obj;
        obj.insert("name", m.value("name").toString());
        obj.insert("mode", m.value("mode").toString());
        obj.insert("host", m.value("host").toString());
        obj.insert("tcp", m.value("tcp").toString());
        obj.insert("port", m.value("port", 2002).toInt());
        obj.insert("orientation", m.value("orientation", QStringLiteral("auto")).toString());
        obj.insert("stretch", m.value("stretch", false).toBool());
        arr.append(obj);
    }

    QJsonObject root;
    root.insert("default_tablet", m_defaultTablet);
    root.insert("tablets", arr);

    QSaveFile file(m_configPath);
    file.setDirectWriteFallback(false);
    if (!file.open(QIODevice::WriteOnly)) {
        setFeedback(tr("Could not save %1").arg(m_configPath), true);
        return false;
    }
    const QByteArray payload = QJsonDocument(root).toJson(QJsonDocument::Indented);
    if (file.write(payload) != payload.size() || !file.commit()) {
        setFeedback(tr("Could not save %1").arg(m_configPath), true);
        return false;
    }
    watchPath(m_configWatcher, m_configPath);
    return true;
}

void Backend::loadStateFile() {
    QFile f(m_statePath);
    if (!f.open(QIODevice::ReadOnly))
        return;
    applyStatusJson(f.readAll());
}

void Backend::applyStatusJson(const QByteArray &data) {
    const QJsonDocument doc = QJsonDocument::fromJson(data);
    if (!doc.isObject())
        return;
    const QJsonObject obj = doc.object();

    const bool running = obj.value("running").toBool(false);
    const bool connected = running && obj.value("connected").toBool(false);
    const bool waiting = running && !connected && obj.value("waiting").toBool(true);
    const QString tablet = obj.value("tablet_name").toString();
    const QString transport = obj.value("transport").toString();
    const QString orientation = obj.value("orientation").toString();
    const QString targetKind = obj.value("target_kind").toString();
    const QString targetValue = obj.value("target_value").toString();
    const QString targetLabel = obj.value("target_label").toString();
    const QString mappedRect = obj.value("mapped_rect").toString();
    const bool visible = obj.value("visible").toBool(true);

    const bool changed = running != m_running || connected != m_connected || waiting != m_waiting
        || tablet != m_activeTablet || transport != m_activeTransport || orientation != m_activeOrientation
        || targetKind != m_targetKind || targetValue != m_targetValue || targetLabel != m_targetLabel
        || mappedRect != m_mappedRect || visible != m_targetVisible;

    m_running = running;
    m_connected = connected;
    m_waiting = waiting;
    m_activeTablet = tablet;
    m_activeTransport = transport;
    m_activeOrientation = orientation;
    m_targetKind = targetKind;
    m_targetValue = targetValue;
    m_targetLabel = targetLabel;
    m_mappedRect = mappedRect;
    m_targetVisible = visible;

    if (changed)
        emit statusChanged();

    if (m_running && !m_activeTablet.isEmpty() && m_activeTablet != m_selectedTablet) {
        for (const QVariant &v : m_tablets) {
            if (v.toMap().value("name").toString().compare(m_activeTablet, Qt::CaseInsensitive) == 0) {
                setSelectedTablet(v.toMap().value("name").toString());
                break;
            }
        }
    }
}

void Backend::setSelectedTablet(const QString &name) {
    if (name == m_selectedTablet)
        return;
    m_selectedTablet = name;
    emit selectedTabletChanged();
}

bool Backend::saveTablet(const QString &originalName,
                         const QString &name,
                         const QString &mode,
                         const QString &host,
                         const QString &tcp,
                         int port,
                         const QString &orientation,
                         bool stretch,
                         bool makeDefault) {
    const QString trimmedName = name.trimmed();
    const QString normMode = mode.trimmed().toLower() == "tcp" ? "tcp" : "ssh";
    const QString trimmedHost = host.trimmed();
    const QString trimmedTcp = tcp.trimmed();

    if (trimmedName.isEmpty()) {
        setFeedback(tr("Enter a name for this reMarkable"), true);
        return false;
    }
    if (normMode == "ssh" && trimmedHost.isEmpty()) {
        setFeedback(tr("Enter an SSH host (for example root@10.11.99.1)"), true);
        return false;
    }
    if (normMode == "tcp" && trimmedTcp.isEmpty()) {
        setFeedback(tr("Enter a TCP address (for example 10.11.99.1:2002)"), true);
        return false;
    }

    const int safePort = (port > 0 && port <= 65535) ? port : 2002;
    const QString safeOrient = orientation.trimmed().isEmpty() ? QStringLiteral("auto") : orientation.trimmed();

    QVariantMap item;
    item.insert("name", trimmedName);
    item.insert("mode", normMode);
    item.insert("host", trimmedHost);
    item.insert("tcp", trimmedTcp);
    item.insert("port", safePort);
    item.insert("orientation", safeOrient);
    item.insert("stretch", stretch);

    int existingIdx = -1;
    for (int i = 0; i < m_tablets.size(); ++i) {
        const QString cur = m_tablets[i].toMap().value("name").toString();
        if (!originalName.isEmpty() && cur.compare(originalName, Qt::CaseInsensitive) == 0) {
            existingIdx = i;
            break;
        }
        if (originalName.isEmpty() && cur.compare(trimmedName, Qt::CaseInsensitive) == 0) {
            existingIdx = i;
            break;
        }
    }

    if (existingIdx >= 0) {
        m_tablets[existingIdx] = item;
        if (!originalName.isEmpty() && m_defaultTablet.compare(originalName, Qt::CaseInsensitive) == 0)
            m_defaultTablet = trimmedName;
    } else {
        m_tablets.append(item);
    }

    if (makeDefault || m_defaultTablet.isEmpty() || m_tablets.size() == 1)
        m_defaultTablet = trimmedName;

    for (QVariant &entry : m_tablets) {
        QVariantMap map = entry.toMap();
        map.insert("isDefault", map.value("name").toString().compare(m_defaultTablet, Qt::CaseInsensitive) == 0);
        entry = map;
    }

    if (!writeConfigFile())
        return false;

    emit configChanged();
    setSelectedTablet(trimmedName);
    setFeedback(tr("Saved %1").arg(trimmedName), false);
    return true;
}

bool Backend::deleteTablet(const QString &name) {
    int idx = -1;
    for (int i = 0; i < m_tablets.size(); ++i) {
        if (m_tablets[i].toMap().value("name").toString().compare(name, Qt::CaseInsensitive) == 0) {
            idx = i;
            break;
        }
    }
    if (idx < 0)
        return false;

    m_tablets.removeAt(idx);
    if (m_defaultTablet.compare(name, Qt::CaseInsensitive) == 0)
        m_defaultTablet = m_tablets.isEmpty() ? QString() : m_tablets.first().toMap().value("name").toString();

    for (QVariant &entry : m_tablets) {
        QVariantMap map = entry.toMap();
        map.insert("isDefault", map.value("name").toString().compare(m_defaultTablet, Qt::CaseInsensitive) == 0);
        entry = map;
    }

    if (!writeConfigFile())
        return false;

    emit configChanged();
    if (m_selectedTablet.compare(name, Qt::CaseInsensitive) == 0)
        setSelectedTablet(m_defaultTablet);
    setFeedback(tr("Removed %1").arg(name), false);
    return true;
}

bool Backend::setDefaultTablet(const QString &name) {
    bool found = false;
    for (const QVariant &entry : m_tablets) {
        if (entry.toMap().value("name").toString().compare(name, Qt::CaseInsensitive) == 0) {
            found = true;
            break;
        }
    }
    if (!found)
        return false;

    m_defaultTablet = name;
    for (QVariant &entry : m_tablets) {
        QVariantMap map = entry.toMap();
        map.insert("isDefault", map.value("name").toString().compare(m_defaultTablet, Qt::CaseInsensitive) == 0);
        entry = map;
    }

    if (!writeConfigFile())
        return false;

    emit configChanged();
    setSelectedTablet(name);
    return true;
}

void Backend::testTabletConnection(const QString &mode, const QString &host, const QString &tcp, int port) {
    const QString bin = resolveCliBinary();
    if (bin.isEmpty()) {
        setTestResult(tr("rmpad CLI not found in PATH"), false);
        return;
    }

    const QString normMode = mode.trimmed().toLower() == "tcp" ? "tcp" : "ssh";
    QStringList args = {"test"};
    if (normMode == "tcp") {
        if (tcp.trimmed().isEmpty()) {
            setTestResult(tr("Enter a TCP address first"), false);
            return;
        }
        args << "-tcp" << tcp.trimmed();
    } else {
        if (host.trimmed().isEmpty()) {
            setTestResult(tr("Enter an SSH host first"), false);
            return;
        }
        args << "-host" << host.trimmed() << "-port" << QString::number(port > 0 ? port : 2002);
    }

    if (m_testProc) {
        m_testProc->kill();
        m_testProc->deleteLater();
    }

    auto *proc = new QProcess(this);
    m_testProc = proc;
    setTesting(true);
    setTestResult(tr("Testing connection..."), true);

    connect(proc, QOverload<int, QProcess::ExitStatus>::of(&QProcess::finished), this,
            [this, proc](int exitCode, QProcess::ExitStatus exitStatus) {
                setTesting(false);
                const QString out = firstNonEmptyLine(proc->readAllStandardOutput());
                const QString err = firstNonEmptyLine(proc->readAllStandardError());
                if (exitStatus == QProcess::NormalExit && exitCode == 0)
                    setTestResult(out.isEmpty() ? tr("Connection succeeded") : out, true);
                else
                    setTestResult(err.isEmpty() ? tr("Connection failed") : err, false);
                proc->deleteLater();
            });
    connect(proc, &QProcess::errorOccurred, this, [this, proc](QProcess::ProcessError) {
        setTesting(false);
        setTestResult(tr("Could not run rmpad CLI"), false);
        proc->deleteLater();
    });

    proc->start(bin, args);
}

void Backend::startDesktop() {
    runStartWithArgs({"-desktop"});
}

void Backend::startWindow(const QString &address) {
    if (address.trimmed().isEmpty())
        return;
    runStartWithArgs({"-window", address.trimmed()});
}

void Backend::startPick() {
    if (!hasConfiguredTablet()) {
        setFeedback(tr("Configure a reMarkable to connect to first"), true);
        return;
    }
    if (m_busy || m_picking)
        return;

    const QString bin = resolveCliBinary();
    if (bin.isEmpty()) {
        setFeedback(tr("rmpad CLI not found in PATH"), true);
        return;
    }

    setPicking(true);
    clearFeedback();
    emit hideForPickRequested();

    // Give Hyprland a moment to unmap this window before slurp freezes the screen.
    QTimer::singleShot(140, this, &Backend::launchPickProcess);
}

void Backend::launchPickProcess() {
    const QString bin = resolveCliBinary();
    auto *proc = new QProcess(this);
    m_actionProc = proc;

    connect(proc, QOverload<int, QProcess::ExitStatus>::of(&QProcess::finished), this,
            [this, proc](int exitCode, QProcess::ExitStatus exitStatus) {
                const QByteArray stdoutData = proc->readAllStandardOutput();
                const QString stderrLine = firstNonEmptyLine(proc->readAllStandardError());
                proc->deleteLater();
                setPicking(false);
                emit restoreAfterPickRequested();

                if (exitStatus != QProcess::NormalExit || exitCode != 0) {
                    if (!stderrLine.isEmpty())
                        setFeedback(stderrLine, true);
                    return;
                }

                const QJsonDocument doc = QJsonDocument::fromJson(stdoutData);
                if (!doc.isObject()) {
                    setFeedback(tr("Invalid target selection"), true);
                    return;
                }
                const QJsonObject obj = doc.object();
                const QString kind = obj.value("kind").toString();
                const QString value = obj.value("value").toString();
                if (kind == "window" && !value.isEmpty())
                    runStartWithArgs({"-window", value});
                else if (kind == "monitor" && !value.isEmpty())
                    runStartWithArgs({"-monitor", value});
                else if (kind == "region" && !value.isEmpty())
                    runStartWithArgs({"-region", value});
                else
                    runStartWithArgs({"-desktop"});
            });

    connect(proc, &QProcess::errorOccurred, this, [this, proc](QProcess::ProcessError) {
        proc->deleteLater();
        setPicking(false);
        emit restoreAfterPickRequested();
        setFeedback(tr("Could not run target picker"), true);
    });

    proc->start(bin, {"pick"});
}

void Backend::runStartWithArgs(const QStringList &targetArgs) {
    if (!hasConfiguredTablet()) {
        setFeedback(tr("Configure a reMarkable to connect to first"), true);
        return;
    }
    const QString bin = resolveCliBinary();
    if (bin.isEmpty()) {
        setFeedback(tr("rmpad CLI not found in PATH"), true);
        return;
    }

    const QString tablet = m_selectedTablet.isEmpty() ? m_defaultTablet : m_selectedTablet;
    QStringList args = {"start", "-json"};
    if (!tablet.isEmpty())
        args << "-tablet" << tablet;
    args << targetArgs;

    if (m_actionProc) {
        m_actionProc->kill();
        m_actionProc->deleteLater();
    }

    auto *proc = new QProcess(this);
    m_actionProc = proc;
    setBusy(true);
    clearFeedback();

    connect(proc, QOverload<int, QProcess::ExitStatus>::of(&QProcess::finished), this,
            [this, proc](int exitCode, QProcess::ExitStatus exitStatus) {
                setBusy(false);
                const QByteArray stdoutData = proc->readAllStandardOutput();
                const QString errLine = firstNonEmptyLine(proc->readAllStandardError());
                proc->deleteLater();

                if (exitStatus == QProcess::NormalExit && exitCode == 0) {
                    applyStatusJson(stdoutData);
                    setFeedback(tr("Target updated"), false);
                } else {
                    setFeedback(errLine.isEmpty() ? tr("Failed to start rmpad") : errLine, true);
                }
            });

    connect(proc, &QProcess::errorOccurred, this, [this, proc](QProcess::ProcessError) {
        setBusy(false);
        proc->deleteLater();
        setFeedback(tr("Could not run rmpad CLI"), true);
    });

    proc->start(bin, args);
}

void Backend::stopSession() {
    const QString bin = resolveCliBinary();
    if (bin.isEmpty()) {
        setFeedback(tr("rmpad CLI not found in PATH"), true);
        return;
    }

    if (m_actionProc) {
        m_actionProc->kill();
        m_actionProc->deleteLater();
    }

    auto *proc = new QProcess(this);
    m_actionProc = proc;
    setBusy(true);

    connect(proc, QOverload<int, QProcess::ExitStatus>::of(&QProcess::finished), this,
            [this, proc](int exitCode, QProcess::ExitStatus exitStatus) {
                setBusy(false);
                const QString errLine = firstNonEmptyLine(proc->readAllStandardError());
                proc->deleteLater();
                if (exitStatus == QProcess::NormalExit && exitCode == 0) {
                    m_running = false;
                    m_connected = false;
                    m_waiting = false;
                    emit statusChanged();
                    setFeedback(tr("Disconnected"), false);
                } else {
                    setFeedback(errLine.isEmpty() ? tr("Failed to stop session") : errLine, true);
                }
            });
    connect(proc, &QProcess::errorOccurred, this, [this, proc](QProcess::ProcessError) {
        setBusy(false);
        proc->deleteLater();
        setFeedback(tr("Could not run rmpad CLI"), true);
    });

    proc->start(bin, {"stop"});
}

void Backend::refreshStatus() {
    const QString bin = resolveCliBinary();
    if (bin.isEmpty())
        return;
    if (m_statusProc && m_statusProc->state() != QProcess::NotRunning)
        return;

    auto *proc = new QProcess(this);
    m_statusProc = proc;
    connect(proc, QOverload<int, QProcess::ExitStatus>::of(&QProcess::finished), this,
            [this, proc](int, QProcess::ExitStatus) {
                const QByteArray out = proc->readAllStandardOutput();
                proc->deleteLater();
                if (!out.trimmed().isEmpty())
                    applyStatusJson(out);
            });
    connect(proc, &QProcess::errorOccurred, this, [proc](QProcess::ProcessError) { proc->deleteLater(); });
    proc->start(bin, {"status", "-json"});
}

void Backend::refreshWindows() {
    const QString bin = resolveCliBinary();
    if (bin.isEmpty())
        return;
    if (m_windowsProc && m_windowsProc->state() != QProcess::NotRunning)
        return;

    auto *proc = new QProcess(this);
    m_windowsProc = proc;
    connect(proc, QOverload<int, QProcess::ExitStatus>::of(&QProcess::finished), this,
            [this, proc](int exitCode, QProcess::ExitStatus exitStatus) {
                const QByteArray out = proc->readAllStandardOutput();
                proc->deleteLater();
                if (exitStatus != QProcess::NormalExit || exitCode != 0)
                    return;

                const QJsonDocument doc = QJsonDocument::fromJson(out);
                if (!doc.isArray())
                    return;

                QVariantList items;
                const QJsonArray arr = doc.array();
                for (const QJsonValue &val : arr) {
                    if (!val.isObject())
                        continue;
                    const QJsonObject o = val.toObject();
                    const QString cls = o.value("class").toString();
                    if (cls.compare("rmpad-gui", Qt::CaseInsensitive) == 0)
                        continue;
                    QVariantMap m;
                    m.insert("address", o.value("address").toString());
                    m.insert("className", cls);
                    m.insert("title", o.value("title").toString());
                    m.insert("label", o.value("label").toString());
                    m.insert("workspace", o.value("workspace").toInt());
                    m.insert("sizeLabel", QString("%1×%2").arg(o.value("w").toInt()).arg(o.value("h").toInt()));
                    items.append(m);
                }
                if (items != m_windows) {
                    m_windows = items;
                    emit windowsChanged();
                }
            });
    connect(proc, &QProcess::errorOccurred, this, [proc](QProcess::ProcessError) { proc->deleteLater(); });
    proc->start(bin, {"list-windows", "-json"});
}

void Backend::clearFeedback() {
    if (!m_feedbackMessage.isEmpty() || m_feedbackIsError) {
        m_feedbackMessage.clear();
        m_feedbackIsError = false;
        emit feedbackChanged();
    }
}

void Backend::clearTestMessage() {
    if (!m_testMessage.isEmpty()) {
        m_testMessage.clear();
        emit testChanged();
    }
}

void Backend::setBusy(bool value) {
    if (m_busy == value)
        return;
    m_busy = value;
    emit busyChanged();
}

void Backend::setPicking(bool value) {
    if (m_picking == value)
        return;
    m_picking = value;
    emit pickingChanged();
}

void Backend::setTesting(bool value) {
    if (m_testing == value)
        return;
    m_testing = value;
    emit testingChanged();
}

void Backend::setFeedback(const QString &message, bool isError) {
    m_feedbackMessage = message;
    m_feedbackIsError = isError;
    emit feedbackChanged();
}

void Backend::setTestResult(const QString &message, bool success) {
    m_testMessage = message;
    m_testSuccess = success;
    emit testChanged();
}
