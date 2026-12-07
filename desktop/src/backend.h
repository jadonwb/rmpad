#pragma once

#include <QFileSystemWatcher>
#include <QObject>
#include <QPointer>
#include <QProcess>
#include <QString>
#include <QVariantList>

class Backend : public QObject {
    Q_OBJECT

    Q_PROPERTY(QVariantList tablets READ tablets NOTIFY configChanged)
    Q_PROPERTY(QString defaultTablet READ defaultTablet NOTIFY configChanged)
    Q_PROPERTY(QString selectedTablet READ selectedTablet WRITE setSelectedTablet NOTIFY selectedTabletChanged)
    Q_PROPERTY(bool hasConfiguredTablet READ hasConfiguredTablet NOTIFY configChanged)
    Q_PROPERTY(QString configFilePath READ configFilePath CONSTANT)
    Q_PROPERTY(bool autoCloseOnTarget READ autoCloseOnTarget CONSTANT)

    Q_PROPERTY(bool running READ running NOTIFY statusChanged)
    Q_PROPERTY(bool connected READ connected NOTIFY statusChanged)
    Q_PROPERTY(bool waiting READ waiting NOTIFY statusChanged)
    Q_PROPERTY(QString activeTablet READ activeTablet NOTIFY statusChanged)
    Q_PROPERTY(QString activeTransport READ activeTransport NOTIFY statusChanged)
    Q_PROPERTY(QString activeOrientation READ activeOrientation NOTIFY statusChanged)
    Q_PROPERTY(QString targetKind READ targetKind NOTIFY statusChanged)
    Q_PROPERTY(QString targetValue READ targetValue NOTIFY statusChanged)
    Q_PROPERTY(QString targetLabel READ targetLabel NOTIFY statusChanged)
    Q_PROPERTY(QString mappedRect READ mappedRect NOTIFY statusChanged)
    Q_PROPERTY(bool targetVisible READ targetVisible NOTIFY statusChanged)

    Q_PROPERTY(QVariantList windows READ windows NOTIFY windowsChanged)

    Q_PROPERTY(bool busy READ busy NOTIFY busyChanged)
    Q_PROPERTY(bool picking READ picking NOTIFY pickingChanged)
    Q_PROPERTY(bool testing READ testing NOTIFY testingChanged)
    Q_PROPERTY(QString feedbackMessage READ feedbackMessage NOTIFY feedbackChanged)
    Q_PROPERTY(bool feedbackIsError READ feedbackIsError NOTIFY feedbackChanged)
    Q_PROPERTY(QString testMessage READ testMessage NOTIFY testChanged)
    Q_PROPERTY(bool testSuccess READ testSuccess NOTIFY testChanged)

public:
    explicit Backend(QObject *parent = nullptr);
    Backend(const QString &configPath, const QString &statePath, const QString &cliBinary, QObject *parent = nullptr);
    ~Backend() override;

    QVariantList tablets() const { return m_tablets; }
    QString defaultTablet() const { return m_defaultTablet; }
    QString selectedTablet() const { return m_selectedTablet; }
    bool hasConfiguredTablet() const { return !m_tablets.isEmpty(); }
    QString configFilePath() const { return m_configPath; }
    bool autoCloseOnTarget() const { return m_autoCloseOnTarget; }

    bool running() const { return m_running; }
    bool connected() const { return m_connected; }
    bool waiting() const { return m_waiting; }
    QString activeTablet() const { return m_activeTablet; }
    QString activeTransport() const { return m_activeTransport; }
    QString activeOrientation() const { return m_activeOrientation; }
    QString targetKind() const { return m_targetKind; }
    QString targetValue() const { return m_targetValue; }
    QString targetLabel() const { return m_targetLabel; }
    QString mappedRect() const { return m_mappedRect; }
    bool targetVisible() const { return m_targetVisible; }

    QVariantList windows() const { return m_windows; }

    bool busy() const { return m_busy; }
    bool picking() const { return m_picking; }
    bool testing() const { return m_testing; }
    QString feedbackMessage() const { return m_feedbackMessage; }
    bool feedbackIsError() const { return m_feedbackIsError; }
    QString testMessage() const { return m_testMessage; }
    bool testSuccess() const { return m_testSuccess; }

    void setSelectedTablet(const QString &name);

    Q_INVOKABLE bool saveTablet(const QString &originalName,
                                const QString &name,
                                const QString &mode,
                                const QString &host,
                                const QString &tcp,
                                int port,
                                bool stretch,
                                bool makeDefault);
    Q_INVOKABLE bool deleteTablet(const QString &name);
    Q_INVOKABLE bool setDefaultTablet(const QString &name);
    Q_INVOKABLE void testTabletConnection(const QString &mode, const QString &host, const QString &tcp, int port);

    Q_INVOKABLE void startDesktop();
    Q_INVOKABLE void startWindow(const QString &address);
    Q_INVOKABLE void startPick();
    Q_INVOKABLE void stopSession();
    Q_INVOKABLE void refreshWindows();
    Q_INVOKABLE void refreshStatus();
    Q_INVOKABLE void clearFeedback();
    Q_INVOKABLE void clearTestMessage();

signals:
    void configChanged();
    void selectedTabletChanged();
    void statusChanged();
    void windowsChanged();
    void busyChanged();
    void pickingChanged();
    void testingChanged();
    void feedbackChanged();
    void testChanged();
    void hideForPickRequested();
    void restoreAfterPickRequested();
    void targetActivated();

private:
    void init();
    QString resolveCliBinary() const;
    void watchPath(QFileSystemWatcher &watcher, const QString &targetPath);
    void loadConfigFile();
    bool writeConfigFile();
    void loadStateFile();
    void applyStatusJson(const QByteArray &data);
    void setBusy(bool value);
    void setPicking(bool value);
    void setTesting(bool value);
    void setFeedback(const QString &message, bool isError);
    void setTestResult(const QString &message, bool success);
    void runStartWithArgs(const QStringList &targetArgs);
    void launchPickProcess();

    QString m_configPath;
    QString m_statePath;
    QString m_cliBinary;
    bool m_autoCloseOnTarget = true;

    QFileSystemWatcher m_configWatcher;
    QFileSystemWatcher m_stateWatcher;

    QVariantList m_tablets;
    QString m_defaultTablet;
    QString m_selectedTablet;

    bool m_running = false;
    bool m_connected = false;
    bool m_waiting = false;
    QString m_activeTablet;
    QString m_activeTransport;
    QString m_activeOrientation;
    QString m_targetKind;
    QString m_targetValue;
    QString m_targetLabel;
    QString m_mappedRect;
    bool m_targetVisible = true;

    QVariantList m_windows;

    bool m_busy = false;
    bool m_picking = false;
    bool m_testing = false;
    QString m_feedbackMessage;
    bool m_feedbackIsError = false;
    QString m_testMessage;
    bool m_testSuccess = false;

    QPointer<QProcess> m_actionProc;
    QPointer<QProcess> m_testProc;
    QPointer<QProcess> m_windowsProc;
    QPointer<QProcess> m_statusProc;
};
