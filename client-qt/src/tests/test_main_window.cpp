#include <QtTest/QtTest>

#include <QApplication>
#include <QDockWidget>
#include <QLabel>
#include <QLineEdit>
#include <QListWidget>
#include <QSettings>
#include <QSignalSpy>
#include <QStandardPaths>
#include <QStatusBar>
#include <QTabWidget>
#include <QTemporaryDir>
#include <QUrl>
#include <QWidget>
#include <memory>

#include "core/app_state.h"
#include "core/models.h"
#include "net/transport_iface.h"
#include "ui/dialogs/command_palette.h"
#include "ui/main_window.h"
#include "ui/theme/light_palette.h"
#include "ui/views/beacon_inspector_drawer.h"

namespace {

class DummyTransport : public sovereign::net::TransportIface {
    Q_OBJECT
public:
    explicit DummyTransport(QObject* parent = nullptr) : TransportIface(parent) {}

    void setBaseUrl(const QUrl& url) override { m_baseUrl = url; }
    QUrl baseUrl() const override { return m_baseUrl; }

    void login(const QString&, const QString&, sovereign::net::ApiCallback) override {}
    void get(const QString&, sovereign::net::ApiCallback) override {}
    void postJson(const QString&, const QJsonValue&, sovereign::net::ApiCallback) override {}
    void putJson(const QString&, const QJsonValue&, sovereign::net::ApiCallback) override {}
    void deleteReq(const QString&, sovereign::net::ApiCallback) override {}
    void postRaw(const QString&, const QByteArray&, const QString&, sovereign::net::ApiCallback) override {}

private:
    QUrl m_baseUrl;
};

} // namespace

class MainWindowTest : public QObject {
    Q_OBJECT

private:
    std::unique_ptr<QTemporaryDir> m_settingsDir;

private slots:
    void initTestCase() {
        QStandardPaths::setTestModeEnabled(true);
        m_settingsDir = std::make_unique<QTemporaryDir>(
            QCoreApplication::applicationDirPath() + QStringLiteral("/settings-test-XXXXXX"));
        QVERIFY2(m_settingsDir->isValid(), qPrintable(m_settingsDir->errorString()));
        QSettings::setDefaultFormat(QSettings::IniFormat);
        QSettings::setPath(QSettings::IniFormat, QSettings::UserScope, m_settingsDir->path());
        if (auto* app = qobject_cast<QApplication*>(QCoreApplication::instance())) {
            sovereign::theme::applyLightTheme(*app);
        }
    }

    void cleanupTestCase() {
        m_settingsDir.reset();
    }

    void closeEventHidesToTrayUntilForceQuit() {
        sovereign::core::AppState state;
        DummyTransport transport;
        sovereign::ui::MainWindow win(&state, &transport);

        int shutdownCalls = 0;
        win.setShutdownCallback([&]() { ++shutdownCalls; });
        win.setTrayEnabledForTesting(true);

        win.show();
        QVERIFY(QTest::qWaitForWindowExposed(&win));
        QVERIFY(win.isVisible());

        // Closing the window while tray is active must hide to tray and NOT shut down.
        win.close();
        QVERIFY(!win.isVisible());
        QCOMPARE(shutdownCalls, 0);

        // Force-quitting via quitApplication() must run shutdown callback once.
        win.quitApplication();
        QCOMPARE(shutdownCalls, 1);
    }

    void commandPaletteFiltersBeaconsAndDomains() {
        sovereign::ui::CommandPalette palette;
        palette.setEntries({
            {QStringLiteral("beacon:b1"),
             QStringLiteral("WIN-DC01"),
             QStringLiteral("CORP\\Administrator @ 10.10.0.10"),
             QStringLiteral("Beacon")},
            {QStringLiteral("domain:ai"),
             QStringLiteral("AI 控制台"),
             QStringLiteral("切换到 AI 与设置工作域"),
             QStringLiteral("工作域")},
            {QStringLiteral("domain:overview"),
             QStringLiteral("总览"),
             QStringLiteral("态势总览仪表盘"),
             QStringLiteral("工作域")},
        });

        const auto dcMatches = palette.filterEntries(QStringLiteral("dc01"));
        QCOMPARE(dcMatches.size(), 1);
        QCOMPARE(dcMatches.first().id, QStringLiteral("beacon:b1"));
        QCOMPARE(dcMatches.first().title, QStringLiteral("WIN-DC01"));

        const auto aiMatches = palette.filterEntries(QStringLiteral("ai"));
        QCOMPARE(aiMatches.size(), 1);
        QCOMPARE(aiMatches.first().id, QStringLiteral("domain:ai"));
        QCOMPARE(aiMatches.first().title, QStringLiteral("AI 控制台"));

        // Verify live search input + activation emits entryActivated(id).
        QSignalSpy activatedSpy(&palette, &sovereign::ui::CommandPalette::entryActivated);
        auto* searchEdit = palette.findChild<QLineEdit*>();
        auto* listWidget = palette.findChild<QListWidget*>();
        QVERIFY(searchEdit != nullptr);
        QVERIFY(listWidget != nullptr);

        searchEdit->setText(QStringLiteral("dc01"));
        QCOMPARE(listWidget->count(), 1);
        QTest::keyClick(searchEdit, Qt::Key_Return);
        QCOMPARE(activatedSpy.count(), 1);
        QCOMPARE(activatedSpy.at(0).at(0).toString(), QStringLiteral("beacon:b1"));
    }

    void openWorkspaceTabDeduplicatesByKey() {
        sovereign::core::AppState state;
        DummyTransport transport;
        sovereign::ui::MainWindow win(&state, &transport);

        auto* dock = win.findChild<QDockWidget*>(QStringLiteral("workspaceDock"));
        QVERIFY(dock != nullptr);
        QVERIFY(dock->isHidden());

        auto* tab1 = new QLabel(QStringLiteral("Terminal B1"));
        auto* tab2 = new QLabel(QStringLiteral("Terminal B1 Duplicate"));

        win.openWorkspaceTab(QStringLiteral("terminal:b1"), QStringLiteral("WIN-DC01 终端"), tab1);
        QVERIFY(win.hasWorkspaceTab(QStringLiteral("terminal:b1")));
        QCOMPARE(win.workspaceTabCount(), 1);
        QCOMPARE(win.activeWorkspaceTabKey(), QStringLiteral("terminal:b1"));
        QVERIFY(!dock->isHidden());

        // Re-opening the same key must deduplicate and keep workspaceTabCount() == 1.
        win.openWorkspaceTab(QStringLiteral("terminal:b1"), QStringLiteral("WIN-DC01 终端"), tab2);
        QCOMPARE(win.workspaceTabCount(), 1);
        QCOMPARE(win.activeWorkspaceTabKey(), QStringLiteral("terminal:b1"));

        // Opening another tab changes active tab, then re-opening terminal:b1 focuses existing tab.
        auto* tabFiles = new QLabel(QStringLiteral("Files B1"));
        win.openWorkspaceTab(QStringLiteral("files:b1"), QStringLiteral("WIN-DC01 文件"), tabFiles);
        QCOMPARE(win.workspaceTabCount(), 2);
        QCOMPARE(win.activeWorkspaceTabKey(), QStringLiteral("files:b1"));

        win.openWorkspaceTab(QStringLiteral("terminal:b1"), QStringLiteral("WIN-DC01 终端"), tab2);
        QCOMPARE(win.workspaceTabCount(), 2);
        QCOMPARE(win.activeWorkspaceTabKey(), QStringLiteral("terminal:b1"));

        delete tab2;

        // Closing all tabs hides workspaceDock and allows re-opening the closed key later.
        auto* tabs = dock->findChild<QTabWidget*>(QStringLiteral("workspaceTabs"));
        QVERIFY(tabs != nullptr);
        QMetaObject::invokeMethod(tabs, "tabCloseRequested", Q_ARG(int, 0));
        QCOMPARE(win.workspaceTabCount(), 1);
        QMetaObject::invokeMethod(tabs, "tabCloseRequested", Q_ARG(int, 0));
        QCOMPARE(win.workspaceTabCount(), 0);
        QVERIFY(!win.hasWorkspaceTab(QStringLiteral("terminal:b1")));
        QVERIFY(dock->isHidden());

        auto* tabReopened = new QLabel(QStringLiteral("Terminal B1 Reopened"));
        win.openWorkspaceTab(QStringLiteral("terminal:b1"), QStringLiteral("WIN-DC01 终端"), tabReopened);
        QCOMPARE(win.workspaceTabCount(), 1);
        QCOMPARE(win.activeWorkspaceTabKey(), QStringLiteral("terminal:b1"));
        QVERIFY(!dock->isHidden());
    }

    void navRailToggleAndCtrlKCommandPalette() {
        sovereign::core::AppState state;
        DummyTransport transport;
        sovereign::ui::MainWindow win(&state, &transport);

        auto* navRail = win.findChild<QWidget*>(QStringLiteral("navRail"));
        QVERIFY(navRail != nullptr);
        QCOMPARE(navRail->width(), 56);

        win.toggleNavExpanded();
        QCOMPARE(navRail->width(), 184);
        win.toggleNavExpanded();
        QCOMPARE(navRail->width(), 56);

        sovereign::core::Beacon b;
        b.id = QStringLiteral("b1");
        b.hostname = QStringLiteral("WIN-DC01");
        b.status = QStringLiteral("online");
        state.setBeacons({b});

        win.show();
        QVERIFY(QTest::qWaitForWindowExposed(&win));
        win.openCommandPalette();

        auto* palette = win.findChild<sovereign::ui::CommandPalette*>();
        QVERIFY(palette != nullptr);
        QVERIFY(palette->isVisible());

        auto* searchEdit = palette->findChild<QLineEdit*>();
        QVERIFY(searchEdit != nullptr);
        searchEdit->setText(QStringLiteral("dc01"));

        QSignalSpy beaconSpy(&win, &sovereign::ui::MainWindow::beaconSelected);
        QTest::keyClick(searchEdit, Qt::Key_Return);
        QCOMPARE(win.currentDomain(), sovereign::ui::WorkDomain::Sessions);
        QCOMPARE(beaconSpy.count(), 1);
        QCOMPARE(beaconSpy.at(0).at(0).toString(), QStringLiteral("b1"));
    }

    void domainSwitchingAndInspectorAndStatusBar() {
        sovereign::core::AppState state;
        DummyTransport transport;
        sovereign::ui::MainWindow win(&state, &transport);

        auto* customSessions = new QLabel(QStringLiteral("Sessions View"));
        win.setDomainWidget(sovereign::ui::WorkDomain::Sessions, customSessions);
        win.switchDomain(sovereign::ui::WorkDomain::Sessions);
        QCOMPARE(win.currentDomain(), sovereign::ui::WorkDomain::Sessions);

        auto* inspectorDock = win.findChild<QDockWidget*>(QStringLiteral("inspectorDrawer"));
        QVERIFY(inspectorDock != nullptr);
        QVERIFY(inspectorDock->isHidden());

        auto* inspectorBody = new QLabel(QStringLiteral("Beacon Details"));
        win.setInspectorWidget(inspectorBody);
        QVERIFY(!inspectorDock->isHidden());
        win.setInspectorVisible(false);
        QVERIFY(inspectorDock->isHidden());

        sovereign::core::Beacon onlineBeacon;
        onlineBeacon.id = QStringLiteral("b-online");
        onlineBeacon.hostname = QStringLiteral("SRV01");
        onlineBeacon.status = QStringLiteral("online");
        state.setBeacons({onlineBeacon});

        sovereign::core::Listener activeListener;
        activeListener.id = QStringLiteral("l-1");
        activeListener.name = QStringLiteral("https-main");
        activeListener.status = QStringLiteral("running");
        state.setListeners({activeListener});

        state.setConnectionMeta(QStringLiteral("https://127.0.0.1:8443"), true, 18);

        QVERIFY(win.statusBar() != nullptr);
        QCOMPARE(win.statusBar()->height(), 28);
    }

    void resetForServerSwitchClosesTabsClearsInspectorAndResetsDomains() {
        sovereign::core::AppState state;
        DummyTransport transport;
        sovereign::ui::MainWindow win(&state, &transport);

        auto* workspaceDock = win.findChild<QDockWidget*>(QStringLiteral("workspaceDock"));
        auto* inspectorDock = win.findChild<QDockWidget*>(QStringLiteral("inspectorDrawer"));
        QVERIFY(workspaceDock != nullptr);
        QVERIFY(inspectorDock != nullptr);

        win.openWorkspaceTab(QStringLiteral("terminal:b1"), QStringLiteral("B1 Terminal"),
                             new QLabel(QStringLiteral("Terminal")));
        QCOMPARE(win.workspaceTabCount(), 1);
        QVERIFY(!workspaceDock->isHidden());

        sovereign::core::Beacon b;
        b.id = QStringLiteral("b1");
        b.hostname = QStringLiteral("DC01");
        win.beaconInspector()->setBeacon(b);
        win.setInspectorVisible(true);
        QVERIFY(win.beaconInspector()->hasBeacon());
        QVERIFY(!inspectorDock->isHidden());

        win.resetForServerSwitch();
        QCOMPARE(win.workspaceTabCount(), 0);
        QVERIFY(workspaceDock->isHidden());
        QVERIFY(!win.beaconInspector()->hasBeacon());
        QVERIFY(inspectorDock->isHidden());
    }
};

QTEST_MAIN(MainWindowTest)
#include "test_main_window.moc"
