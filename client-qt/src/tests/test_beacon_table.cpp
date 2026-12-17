#include <QtTest/QtTest>

#include <QApplication>
#include <QDockWidget>
#include <QElapsedTimer>
#include <QFrame>
#include <QHeaderView>
#include <QJsonDocument>
#include <QJsonObject>
#include <QLabel>
#include <QLineEdit>
#include <QPushButton>
#include <QSettings>
#include <QSignalSpy>
#include <QSpinBox>
#include <QStandardPaths>
#include <QTableView>
#include <QTemporaryDir>
#include <QToolButton>
#include <QUrl>
#include <memory>

#include "core/app_state.h"
#include "core/models.h"
#include "models/beacon_table_model.h"
#include "net/transport_iface.h"
#include "ui/main_window.h"
#include "ui/theme/light_palette.h"
#include "ui/theme/pill_delegate.h"
#include "ui/views/beacon_inspector_drawer.h"
#include "ui/views/sessions_view.h"

namespace {

struct RecordedPost {
    QString path;
    QJsonValue body;
};

class RecordingTransport : public sovereign::net::TransportIface {
    Q_OBJECT
public:
    explicit RecordingTransport(QObject* parent = nullptr) : TransportIface(parent) {}

    void setBaseUrl(const QUrl& url) override { m_baseUrl = url; }
    QUrl baseUrl() const override { return m_baseUrl; }

    void login(const QString&, const QString&, sovereign::net::ApiCallback) override {}
    void get(const QString& path, sovereign::net::ApiCallback cb) override {
        getPaths.append(path);
        if (cb) {
            cb(nextGetBody, nextGetStatus, nextGetError);
        }
    }
    void postJson(const QString& path, const QJsonValue& body, sovereign::net::ApiCallback cb) override {
        posts.append({path, body});
        if (deferPosts) {
            pendingPostCallbacks.append(std::move(cb));
            return;
        }
        if (cb) {
            cb(QByteArrayLiteral("{}"), nextPostStatus, nextPostError);
        }
    }
    void flushDeferredPosts(int status = 200, const QString& err = {}) {
        auto cbs = std::move(pendingPostCallbacks);
        pendingPostCallbacks.clear();
        for (const auto& cb : cbs) {
            if (cb) {
                cb(QByteArrayLiteral("{}"), status, err);
            }
        }
    }
    void putJson(const QString&, const QJsonValue&, sovereign::net::ApiCallback) override {}
    void deleteReq(const QString&, sovereign::net::ApiCallback) override {}
    void postRaw(const QString&, const QByteArray&, const QString&, sovereign::net::ApiCallback) override {}

    QStringList getPaths;
    QByteArray nextGetBody = QByteArrayLiteral("[]");
    int nextGetStatus = 200;
    QString nextGetError;
    bool deferPosts = false;
    int nextPostStatus = 200;
    QString nextPostError;
    QList<sovereign::net::ApiCallback> pendingPostCallbacks;
    QList<RecordedPost> posts;

private:
    QUrl m_baseUrl;
};

sovereign::core::Beacon makeBeacon(const QString& id,
                                   const QString& hostname,
                                   const QString& internalIp,
                                   const QString& externalIp,
                                   const QString& username,
                                   const QString& integrity,
                                   const QString& status,
                                   const QString& note = {},
                                   const QStringList& tags = {}) {
    sovereign::core::Beacon b;
    b.id = id;
    b.hostname = hostname;
    b.internalIp = internalIp;
    b.externalIp = externalIp;
    b.username = username;
    b.os = QStringLiteral("windows");
    b.arch = QStringLiteral("amd64");
    b.pid = 4242;
    b.processName = QStringLiteral("svchost.exe");
    b.integrity = integrity;
    b.status = status;
    b.sleepSec = 10;
    b.jitterPct = 15;
    b.lastSeen = QStringLiteral("2026-12-17T03:00:00Z");
    b.note = note;
    b.tags = tags;
    return b;
}

} // namespace

class BeaconTableTest : public QObject {
    Q_OBJECT

private:
    std::unique_ptr<QTemporaryDir> m_settingsDir;

private slots:
    void initTestCase() {
        QStandardPaths::setTestModeEnabled(true);
        m_settingsDir = std::make_unique<QTemporaryDir>(
            QCoreApplication::applicationDirPath() + QStringLiteral("/beacon-table-settings-XXXXXX"));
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

    void virtualModelHandles10000BeaconsFast() {
        sovereign::models::BeaconTableModel model;
        sovereign::models::BeaconFilterProxyModel proxy;
        proxy.setSourceModel(&model);

        QList<sovereign::core::Beacon> beacons;
        beacons.reserve(10000);
        for (int i = 0; i < 10000; ++i) {
            const QString status = (i % 3 == 0) ? QStringLiteral("online")
                                 : (i % 3 == 1) ? QStringLiteral("sleep")
                                                : QStringLiteral("offline");
            const QString integrity = (i % 2 == 0) ? QStringLiteral("high")
                                                   : QStringLiteral("medium");
            beacons.append(makeBeacon(
                QStringLiteral("b-%1").arg(i),
                QStringLiteral("HOST-%1").arg(i),
                QStringLiteral("10.%1.%2.%3").arg((i / 65536) % 256).arg((i / 256) % 256).arg(i % 256),
                QStringLiteral("203.0.113.%1").arg(i % 250),
                QStringLiteral("user%1").arg(i),
                integrity,
                status,
                QStringLiteral("note-%1").arg(i)));
        }

        model.setBeacons(beacons);
        QCOMPARE(model.rowCount(), 10000);
        QCOMPARE(proxy.rowCount(), 10000);

        // Verify ColStatus DisplayRole + PillKind in Qt::UserRole + 1.
        const QModelIndex statusOnline = model.index(0, sovereign::models::BeaconTableModel::ColStatus);
        QCOMPARE(statusOnline.data(Qt::DisplayRole).toString(), QStringLiteral("在线"));
        QCOMPARE(statusOnline.data(Qt::UserRole + 1).value<sovereign::theme::PillKind>(),
                 sovereign::theme::PillKind::Online);

        const QModelIndex statusSleep = model.index(1, sovereign::models::BeaconTableModel::ColStatus);
        QCOMPARE(statusSleep.data(Qt::DisplayRole).toString(), QStringLiteral("休眠"));
        QCOMPARE(statusSleep.data(Qt::UserRole + 1).value<sovereign::theme::PillKind>(),
                 sovereign::theme::PillKind::Sleep);

        const QModelIndex statusOffline = model.index(2, sovereign::models::BeaconTableModel::ColStatus);
        QCOMPARE(statusOffline.data(Qt::DisplayRole).toString(), QStringLiteral("离线"));
        QCOMPARE(statusOffline.data(Qt::UserRole + 1).value<sovereign::theme::PillKind>(),
                 sovereign::theme::PillKind::Offline);

        // Verify ColUser integrity badge in Qt::UserRole + 1.
        const QModelIndex userHigh = model.index(0, sovereign::models::BeaconTableModel::ColUser);
        QCOMPARE(userHigh.data(Qt::DisplayRole).toString(), QStringLiteral("user0"));
        QCOMPARE(userHigh.data(Qt::UserRole + 1).value<sovereign::theme::PillKind>(),
                 sovereign::theme::PillKind::Elevated);

        const QModelIndex userMed = model.index(1, sovereign::models::BeaconTableModel::ColUser);
        QCOMPARE(userMed.data(Qt::UserRole + 1).value<sovereign::theme::PillKind>(),
                 sovereign::theme::PillKind::Neutral);

        QElapsedTimer timer;
        timer.start();
        proxy.setSearchText(QStringLiteral("host-9876"));
        const int matchedHostRows = proxy.rowCount();
        const qint64 hostElapsedMs = timer.elapsed();

        QCOMPARE(matchedHostRows, 1);
        QVERIFY2(hostElapsedMs < 50, qPrintable(QStringLiteral("Hostname filter took %1 ms").arg(hostElapsedMs)));

        timer.restart();
        proxy.setSearchText(QStringLiteral("10.0.38."));
        const int matchedIpRows = proxy.rowCount();
        const qint64 ipElapsedMs = timer.elapsed();

        QVERIFY(matchedIpRows > 0);
        QVERIFY2(ipElapsedMs < 50, qPrintable(QStringLiteral("IP filter took %1 ms").arg(ipElapsedMs)));
    }

    void filterProxyMatchesStatusAndSearchText() {
        sovereign::models::BeaconTableModel model;
        sovereign::models::BeaconFilterProxyModel proxy;
        proxy.setSourceModel(&model);

        model.setBeacons({
            makeBeacon(QStringLiteral("1"), QStringLiteral("DC-01"), QStringLiteral("10.10.0.10"),
                       QStringLiteral("198.51.100.1"), QStringLiteral("CORP\\Administrator"),
                       QStringLiteral("system"), QStringLiteral("online"),
                       QStringLiteral("primary domain controller"),
                       {QStringLiteral("dc"), QStringLiteral("prod")}),
            makeBeacon(QStringLiteral("2"), QStringLiteral("WS-02"), QStringLiteral("10.10.0.22"),
                       QStringLiteral("198.51.100.2"), QStringLiteral("CORP\\jdoe"),
                       QStringLiteral("medium"), QStringLiteral("sleep"),
                       QStringLiteral("finance workstation"),
                       {QStringLiteral("workstation")}),
            makeBeacon(QStringLiteral("3"), QStringLiteral("SRV-03"), QStringLiteral("10.10.1.33"),
                       QStringLiteral("198.51.100.3"), QStringLiteral("root"),
                       QStringLiteral("root"), QStringLiteral("offline"),
                       QStringLiteral("legacy db"),
                       {QStringLiteral("dc"), QStringLiteral("archive")}),
        });

        QCOMPARE(proxy.rowCount(), 3);

        proxy.setStatusFilter(QStringLiteral("online"));
        QCOMPARE(proxy.rowCount(), 1);
        QCOMPARE(proxy.index(0, sovereign::models::BeaconTableModel::ColHostname).data().toString(),
                 QStringLiteral("DC-01"));

        proxy.setStatusFilter(QStringLiteral("sleep"));
        QCOMPARE(proxy.rowCount(), 1);
        QCOMPARE(proxy.index(0, sovereign::models::BeaconTableModel::ColHostname).data().toString(),
                 QStringLiteral("WS-02"));

        proxy.setStatusFilter(QString());
        proxy.setTagFilter(QStringLiteral("DC"));
        QCOMPARE(proxy.rowCount(), 2);

        proxy.setSearchText(QStringLiteral("198.51.100.3"));
        QCOMPARE(proxy.rowCount(), 1);
        QCOMPARE(proxy.index(0, sovereign::models::BeaconTableModel::ColHostname).data().toString(),
                 QStringLiteral("SRV-03"));

        proxy.setTagFilter(QString());
        proxy.setSearchText(QStringLiteral("finance"));
        QCOMPARE(proxy.rowCount(), 1);
        QCOMPARE(proxy.index(0, sovereign::models::BeaconTableModel::ColHostname).data().toString(),
                 QStringLiteral("WS-02"));
    }

    void coalescedUpsertUpdatesExistingRowWithoutDuplicates() {
        sovereign::models::BeaconTableModel model;
        QSignalSpy dataChangedSpy(&model, &QAbstractItemModel::dataChanged);

        auto beacon = makeBeacon(QStringLiteral("b-dup"), QStringLiteral("WIN-10"),
                                 QStringLiteral("192.168.1.10"), QStringLiteral("1.2.3.4"),
                                 QStringLiteral("alice"), QStringLiteral("medium"),
                                 QStringLiteral("online"), QStringLiteral("initial"));
        model.upsertBeacon(beacon);
        QCOMPARE(model.rowCount(), 1);
        QCOMPARE(model.rowForId(QStringLiteral("b-dup")), 0);

        for (int i = 1; i <= 25; ++i) {
            beacon.note = QStringLiteral("rev-%1").arg(i);
            beacon.sleepSec = i * 5;
            beacon.status = (i % 2 == 0) ? QStringLiteral("sleep") : QStringLiteral("online");
            model.upsertBeacon(beacon);
        }

        QCOMPARE(model.rowCount(), 1);
        QCOMPARE(model.rowForId(QStringLiteral("b-dup")), 0);
        // Updates are coalesced via the 100ms dirty timer rather than emitting 25 signals immediately.
        QCOMPARE(dataChangedSpy.count(), 0);

        model.flushPendingUpdates();
        QCOMPARE(dataChangedSpy.count(), 1);

        const auto* stored = model.beaconAt(0);
        QVERIFY(stored != nullptr);
        QCOMPARE(stored->note, QStringLiteral("rev-25"));
        QCOMPARE(stored->sleepSec, 125);
        QCOMPARE(stored->status, QStringLiteral("online"));

        // Also verify timer-driven automatic flush works without manual flushPendingUpdates().
        beacon.note = QStringLiteral("auto-flushed");
        model.upsertBeacon(beacon);
        QTRY_VERIFY_WITH_TIMEOUT(dataChangedSpy.count() == 2, 500);
        QCOMPARE(model.beaconAt(0)->note, QStringLiteral("auto-flushed"));

        model.removeBeacon(QStringLiteral("b-dup"));
        QCOMPARE(model.rowCount(), 0);
        QCOMPARE(model.rowForId(QStringLiteral("b-dup")), -1);
    }

    void inspectorDrawerSubmitsSleepAndNoteAndEmitsWorkspaceSignals() {
        RecordingTransport transport;
        sovereign::ui::BeaconInspectorDrawer drawer(&transport);

        const auto beacon = makeBeacon(QStringLiteral("b-42"), QStringLiteral("APP-01"),
                                       QStringLiteral("10.0.0.42"), QStringLiteral("198.51.100.42"),
                                       QStringLiteral("SYSTEM"), QStringLiteral("system"),
                                       QStringLiteral("online"), QStringLiteral("old note"),
                                       {QStringLiteral("prod")});
        drawer.setBeacon(beacon);

        auto* sleepSpin = drawer.findChild<QSpinBox*>(QStringLiteral("sleepSecSpin"));
        auto* jitterSpin = drawer.findChild<QSpinBox*>(QStringLiteral("jitterPctSpin"));
        auto* saveSleepBtn = drawer.findChild<QPushButton*>(QStringLiteral("saveSleepBtn"));
        QVERIFY(sleepSpin != nullptr);
        QVERIFY(jitterSpin != nullptr);
        QVERIFY(saveSleepBtn != nullptr);

        sleepSpin->setValue(30);
        jitterSpin->setValue(20);
        saveSleepBtn->click();

        QCOMPARE(transport.posts.size(), 1);
        QCOMPARE(transport.posts.at(0).path, QStringLiteral("/agents/b-42/set_sleep"));
        const QJsonObject sleepObj = transport.posts.at(0).body.toObject();
        QCOMPARE(sleepObj.value(QStringLiteral("interval")).toInt(), 30);
        QCOMPARE(sleepObj.value(QStringLiteral("jitter")).toInt(), 20);

        auto* noteEdit = drawer.findChild<QLineEdit*>(QStringLiteral("noteEdit"));
        auto* saveNoteBtn = drawer.findChild<QPushButton*>(QStringLiteral("saveNoteBtn"));
        QVERIFY(noteEdit != nullptr);
        QVERIFY(saveNoteBtn != nullptr);

        noteEdit->setText(QStringLiteral("updated note"));
        saveNoteBtn->click();

        QCOMPARE(transport.posts.size(), 2);
        QCOMPARE(transport.posts.at(1).path, QStringLiteral("/agents/b-42/note"));
        QCOMPARE(transport.posts.at(1).body.toObject().value(QStringLiteral("notes")).toString(),
                 QStringLiteral("updated note"));

        QSignalSpy termSpy(&drawer, &sovereign::ui::BeaconInspectorDrawer::openTerminalRequested);
        QSignalSpy filesSpy(&drawer, &sovereign::ui::BeaconInspectorDrawer::openFilesRequested);
        auto* termBtn = drawer.findChild<QPushButton*>(QStringLiteral("openTerminalBtn"));
        auto* filesBtn = drawer.findChild<QPushButton*>(QStringLiteral("openFilesBtn"));
        QVERIFY(termBtn != nullptr);
        QVERIFY(filesBtn != nullptr);
        termBtn->click();
        filesBtn->click();
        QCOMPARE(termSpy.count(), 1);
        QCOMPARE(termSpy.at(0).at(0).toString(), QStringLiteral("b-42"));
        QCOMPARE(filesSpy.count(), 1);
        QCOMPARE(filesSpy.at(0).at(0).toString(), QStringLiteral("b-42"));
    }

    void sessionsViewRendersAndFiltersAndSwitchesTopology() {
        sovereign::core::AppState state;
        RecordingTransport transport;
        state.setBeacons({
            makeBeacon(QStringLiteral("s1"), QStringLiteral("WEB-01"), QStringLiteral("10.1.1.10"),
                       QString(), QStringLiteral("www-data"), QStringLiteral("low"),
                       QStringLiteral("online")),
            makeBeacon(QStringLiteral("s2"), QStringLiteral("DC-02"), QStringLiteral("10.1.1.20"),
                       QString(), QStringLiteral("Administrator"), QStringLiteral("high"),
                       QStringLiteral("sleep")),
        });

        sovereign::ui::SessionsView view(&state, &transport);
        QTableView* table = view.tableView();
        QVERIFY(table != nullptr);
        QCOMPARE(table->verticalHeader()->defaultSectionSize(), 34);
        QCOMPARE(view.proxyModel()->rowCount(), 2);

        auto* searchEdit = view.findChild<QLineEdit*>(QStringLiteral("sessionsSearchEdit"));
        QVERIFY(searchEdit != nullptr);
        searchEdit->setText(QStringLiteral("DC-02"));
        QCOMPARE(view.proxyModel()->rowCount(), 1);

        searchEdit->clear();
        QCOMPARE(view.proxyModel()->rowCount(), 2);

        auto* onlineChip = view.findChild<QToolButton*>(QStringLiteral("statusChipOnline"));
        QVERIFY(onlineChip != nullptr);
        onlineChip->click();
        QCOMPARE(view.proxyModel()->rowCount(), 1);

        auto* allChip = view.findChild<QToolButton*>(QStringLiteral("statusChipAll"));
        QVERIFY(allChip != nullptr);
        allChip->click();
        QCOMPARE(view.proxyModel()->rowCount(), 2);

        auto* topoPlaceholder = new QLabel(QStringLiteral("Topology Hook"));
        view.setTopologyWidget(topoPlaceholder);
        auto* topoToggle = view.findChild<QToolButton*>(QStringLiteral("viewToggleTopology"));
        QVERIFY(topoToggle != nullptr);
        topoToggle->click();
        QVERIFY(topoPlaceholder->isVisibleTo(&view));
    }

    void mainWindowWiresSessionsViewAndInspectorDrawer() {
        sovereign::core::AppState state;
        RecordingTransport transport;
        state.setBeacons({
            makeBeacon(QStringLiteral("b-mw"), QStringLiteral("MW-HOST"), QStringLiteral("10.2.3.4"),
                       QString(), QStringLiteral("CORP\\ops"), QStringLiteral("high"),
                       QStringLiteral("online")),
        });

        sovereign::ui::MainWindow win(&state, &transport);
        QVERIFY(win.sessionsView() != nullptr);
        QVERIFY(win.beaconInspector() != nullptr);

        auto* inspectorDock = win.findChild<QDockWidget*>(QStringLiteral("inspectorDrawer"));
        QVERIFY(inspectorDock != nullptr);
        QVERIFY(inspectorDock->isHidden());

        win.sessionsView()->selectBeaconById(QStringLiteral("b-mw"));
        QVERIFY(!inspectorDock->isHidden());
        QCOMPARE(win.beaconInspector()->currentBeacon().id, QStringLiteral("b-mw"));

        auto* termBtn = win.beaconInspector()->findChild<QPushButton*>(QStringLiteral("openTerminalBtn"));
        QVERIFY(termBtn != nullptr);
        termBtn->click();
        QVERIFY(win.hasWorkspaceTab(QStringLiteral("terminal:b-mw")));
    }

    void refreshBeaconPreservesInProgressEdits() {
        RecordingTransport transport;
        sovereign::ui::BeaconInspectorDrawer drawer(&transport);

        auto b1 = makeBeacon(QStringLiteral("b-edit"), QStringLiteral("EDIT-HOST"),
                             QStringLiteral("10.0.0.5"), QString(),
                             QStringLiteral("alice"), QStringLiteral("medium"),
                             QStringLiteral("online"), QStringLiteral("initial"));
        b1.sleepSec = 10;
        b1.jitterPct = 15;
        drawer.setBeacon(b1);

        auto* sleepSpin = drawer.findChild<QSpinBox*>(QStringLiteral("sleepSecSpin"));
        auto* jitterSpin = drawer.findChild<QSpinBox*>(QStringLiteral("jitterPctSpin"));
        auto* noteEdit = drawer.findChild<QLineEdit*>(QStringLiteral("noteEdit"));
        auto* saveSleepBtn = drawer.findChild<QPushButton*>(QStringLiteral("saveSleepBtn"));
        QVERIFY(sleepSpin && jitterSpin && noteEdit && saveSleepBtn);

        // Save once so a feedback label is visible, then start editing again.
        saveSleepBtn->click();
        sleepSpin->setValue(45);
        jitterSpin->setValue(33);
        noteEdit->clear();
        QTest::keyClicks(noteEdit, QStringLiteral("unsaved draft"));

        auto updated = b1;
        updated.status = QStringLiteral("sleep");
        updated.lastSeen = QStringLiteral("2026-12-17T04:00:00Z");
        updated.sleepSec = 99;
        updated.jitterPct = 50;
        updated.note = QStringLiteral("server-overwrite");
        drawer.refreshBeacon(updated);

        QCOMPARE(drawer.currentBeacon().status, QStringLiteral("sleep"));
        QCOMPARE(drawer.currentBeacon().lastSeen, QStringLiteral("2026-12-17T04:00:00Z"));
        QCOMPARE(sleepSpin->value(), 45);
        QCOMPARE(jitterSpin->value(), 33);
        QCOMPARE(noteEdit->text(), QStringLiteral("unsaved draft"));
    }

    void inspectorDrawerGuardsStaleSelectionCallback() {
        RecordingTransport transport;
        transport.deferPosts = true;
        sovereign::ui::BeaconInspectorDrawer drawer(&transport);

        auto b1 = makeBeacon(QStringLiteral("b-1"), QStringLiteral("H1"), QStringLiteral("10.0.0.1"),
                             QString(), QStringLiteral("u1"), QStringLiteral("low"),
                             QStringLiteral("online"), QStringLiteral("note-1"));
        b1.sleepSec = 10;
        b1.jitterPct = 5;
        auto b2 = makeBeacon(QStringLiteral("b-2"), QStringLiteral("H2"), QStringLiteral("10.0.0.2"),
                             QString(), QStringLiteral("u2"), QStringLiteral("high"),
                             QStringLiteral("sleep"), QStringLiteral("note-2"));
        b2.sleepSec = 60;
        b2.jitterPct = 25;

        drawer.setBeacon(b1);
        auto* sleepSpin = drawer.findChild<QSpinBox*>(QStringLiteral("sleepSecSpin"));
        auto* noteEdit = drawer.findChild<QLineEdit*>(QStringLiteral("noteEdit"));
        auto* saveSleepBtn = drawer.findChild<QPushButton*>(QStringLiteral("saveSleepBtn"));
        auto* saveNoteBtn = drawer.findChild<QPushButton*>(QStringLiteral("saveNoteBtn"));
        QVERIFY(sleepSpin && noteEdit && saveSleepBtn && saveNoteBtn);

        sleepSpin->setValue(30);
        noteEdit->setText(QStringLiteral("stale-note"));
        saveSleepBtn->click();
        saveNoteBtn->click();
        QCOMPARE(transport.pendingPostCallbacks.size(), 2);

        // Operator switches to b2 before b1 responses return.
        drawer.setBeacon(b2);
        QVERIFY(saveSleepBtn->isEnabled());
        QVERIFY(saveNoteBtn->isEnabled());

        transport.flushDeferredPosts(500, QStringLiteral("timeout"));

        QCOMPARE(drawer.currentBeacon().id, QStringLiteral("b-2"));
        QCOMPARE(drawer.currentBeacon().sleepSec, 60);
        QCOMPARE(drawer.currentBeacon().note, QStringLiteral("note-2"));
        QCOMPARE(sleepSpin->value(), 60);
        QCOMPARE(noteEdit->text(), QStringLiteral("note-2"));
    }

    void sessionsViewSurfacesHttpAndNetworkErrors() {
        sovereign::core::AppState state;
        RecordingTransport transport;
        sovereign::ui::SessionsView view(&state, &transport);

        auto* refreshBtn = view.findChild<QPushButton*>(QStringLiteral("sessionsRefreshBtn"));
        auto* errorBanner = view.findChild<QFrame*>(QStringLiteral("sessionsErrorBanner"));
        auto* errorLabel = view.findChild<QLabel*>(QStringLiteral("sessionsErrorLabel"));
        QVERIFY(refreshBtn && errorBanner && errorLabel);
        QVERIFY(errorBanner->isHidden());

        transport.nextGetStatus = 502;
        transport.nextGetError = QStringLiteral("Bad Gateway");
        refreshBtn->click();

        QVERIFY(!errorBanner->isHidden());
        QVERIFY(errorLabel->text().contains(QStringLiteral("Bad Gateway")));

        transport.nextGetStatus = 200;
        transport.nextGetError.clear();
        refreshBtn->click();
        QVERIFY(errorBanner->isHidden());
    }
};

QTEST_MAIN(BeaconTableTest)
#include "test_beacon_table.moc"
