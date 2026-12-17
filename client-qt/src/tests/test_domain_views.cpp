#include <QtTest/QtTest>

#include <QApplication>
#include <QComboBox>
#include <QFrame>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QLabel>
#include <QLineEdit>
#include <QPlainTextEdit>
#include <QPushButton>
#include <QSettings>
#include <QSignalSpy>
#include <QSpinBox>
#include <QStandardPaths>
#include <QTabWidget>
#include <QTableView>
#include <QTemporaryDir>
#include <QTimer>
#include <QToolButton>
#include <QUrl>
#include <memory>

#include "core/app_state.h"
#include "core/models.h"
#include "models/event_list_model.h"
#include "models/task_table_model.h"
#include "net/transport_iface.h"
#include "ui/dialogs/listener_dialog.h"
#include "ui/dialogs/payload_dialog.h"
#include "ui/main_window.h"
#include "ui/theme/light_palette.h"
#include "ui/theme/pill_delegate.h"
#include "ui/views/events_audit_view.h"
#include "ui/views/infra_payloads_view.h"
#include "ui/views/ops_loot_view.h"
#include "ui/views/overview_view.h"

namespace {

struct RecordedRequest {
    QString method;
    QString path;
    QByteArray rawBody;
    QJsonValue jsonBody;
};

class MockTransport : public sovereign::net::TransportIface {
    Q_OBJECT
public:
    explicit MockTransport(QObject* parent = nullptr) : TransportIface(parent) {}

    void setBaseUrl(const QUrl& url) override { m_baseUrl = url; }
    QUrl baseUrl() const override { return m_baseUrl; }

    void login(const QString&, const QString&, sovereign::net::ApiCallback) override {}

    void get(const QString& path, sovereign::net::ApiCallback cb) override {
        requests.append({QStringLiteral("GET"), path, {}, {}});
        if (deferGets) {
            deferredGets.append({path, std::move(cb)});
            return;
        }
        if (cb) {
            if (routes.contains(path)) {
                const auto& r = routes[path];
                cb(r.body, r.status, r.error);
            } else {
                cb(defaultGetBody, defaultGetStatus, defaultGetError);
            }
        }
    }

    void flushDeferredGet(int index) {
        if (index < 0 || index >= deferredGets.size()) return;
        const auto item = deferredGets.at(index);
        if (!item.cb) return;
        if (routes.contains(item.path)) {
            const auto& r = routes[item.path];
            item.cb(r.body, r.status, r.error);
        } else {
            item.cb(defaultGetBody, defaultGetStatus, defaultGetError);
        }
    }

    void postJson(const QString& path, const QJsonValue& body, sovereign::net::ApiCallback cb) override {
        requests.append({QStringLiteral("POST_JSON"), path, {}, body});
        if (cb) {
            if (routes.contains(path)) {
                const auto& r = routes[path];
                cb(r.body, r.status, r.error);
            } else {
                cb(QByteArrayLiteral("{\"success\":true}"), defaultPostStatus, defaultPostError);
            }
        }
    }

    void putJson(const QString& path, const QJsonValue& body, sovereign::net::ApiCallback cb) override {
        requests.append({QStringLiteral("PUT_JSON"), path, {}, body});
        if (cb) {
            cb(QByteArrayLiteral("{\"success\":true}"), defaultPostStatus, defaultPostError);
        }
    }

    void deleteReq(const QString& path, sovereign::net::ApiCallback cb) override {
        requests.append({QStringLiteral("DELETE"), path, {}, {}});
        if (cb) {
            cb(QByteArrayLiteral("{\"success\":true}"), defaultPostStatus, defaultPostError);
        }
    }

    void postRaw(const QString& path, const QByteArray& data, const QString&, sovereign::net::ApiCallback cb) override {
        requests.append({QStringLiteral("POST_RAW"), path, data, {}});
        if (cb) {
            if (routes.contains(path)) {
                const auto& r = routes[path];
                cb(r.body, r.status, r.error);
            } else {
                cb(QByteArrayLiteral("{\"success\":true}"), defaultPostStatus, defaultPostError);
            }
        }
    }

    struct RouteReply {
        QByteArray body;
        int status = 200;
        QString error;
    };

    struct DeferredGet {
        QString path;
        sovereign::net::ApiCallback cb;
    };

    QHash<QString, RouteReply> routes;
    QByteArray defaultGetBody = QByteArrayLiteral("{}");
    int defaultGetStatus = 200;
    QString defaultGetError;
    int defaultPostStatus = 200;
    QString defaultPostError;
    bool deferGets = false;
    QList<DeferredGet> deferredGets;
    QList<RecordedRequest> requests;

private:
    QUrl m_baseUrl{QStringLiteral("https://127.0.0.1:8000")};
};

sovereign::core::Beacon makeBeacon(const QString& id, const QString& hostname, const QString& status) {
    sovereign::core::Beacon b;
    b.id = id;
    b.hostname = hostname;
    b.internalIp = QStringLiteral("10.0.0.10");
    b.username = QStringLiteral("CORP\\alice");
    b.os = QStringLiteral("windows");
    b.arch = QStringLiteral("amd64");
    b.status = status;
    b.sleepSec = 5;
    b.jitterPct = 10;
    b.lastSeen = QStringLiteral("2026-12-17T04:00:00Z");
    return b;
}

} // namespace

class DomainViewsTest : public QObject {
    Q_OBJECT

private:
    std::unique_ptr<QTemporaryDir> m_settingsDir;

private slots:
    void initTestCase() {
        QStandardPaths::setTestModeEnabled(true);
        m_settingsDir = std::make_unique<QTemporaryDir>(
            QCoreApplication::applicationDirPath() + QStringLiteral("/domain-views-settings-XXXXXX"));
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

    void overviewKpiCountsReflectAppState() {
        sovereign::core::AppState state;
        MockTransport transport;
        sovereign::ui::OverviewView view(&state, &transport);

        QCOMPARE(view.onlineBeaconsCount(), 0);
        QCOMPARE(view.activeListenersCount(), 0);
        QCOMPARE(view.eventCount(), 0);

        state.setBeacons({
            makeBeacon(QStringLiteral("b1"), QStringLiteral("DC-01"), QStringLiteral("online")),
            makeBeacon(QStringLiteral("b2"), QStringLiteral("WS-02"), QStringLiteral("sleep")),
            makeBeacon(QStringLiteral("b3"), QStringLiteral("SRV-03"), QStringLiteral("online")),
        });
        QCOMPARE(view.onlineBeaconsCount(), 2);

        sovereign::core::Listener l1;
        l1.id = QStringLiteral("1");
        l1.name = QStringLiteral("https-main");
        l1.protocol = QStringLiteral("https");
        l1.host = QStringLiteral("0.0.0.0");
        l1.port = 443;
        l1.status = QStringLiteral("running");

        sovereign::core::Listener l2;
        l2.id = QStringLiteral("2");
        l2.name = QStringLiteral("http-backup");
        l2.protocol = QStringLiteral("http");
        l2.host = QStringLiteral("0.0.0.0");
        l2.port = 8080;
        l2.status = QStringLiteral("stopped");

        state.setListeners({l1, l2});
        QCOMPARE(view.activeListenersCount(), 1);

        state.handleWsFrame(QStringLiteral("event"), QJsonObject{
            {QStringLiteral("id"), QStringLiteral("e1")},
            {QStringLiteral("level"), QStringLiteral("info")},
            {QStringLiteral("category"), QStringLiteral("checkin")},
            {QStringLiteral("message"), QStringLiteral("Beacon DC-01 checked in")},
        });
        state.handleWsFrame(QStringLiteral("event"), QJsonObject{
            {QStringLiteral("id"), QStringLiteral("e2")},
            {QStringLiteral("level"), QStringLiteral("error")},
            {QStringLiteral("category"), QStringLiteral("listener")},
            {QStringLiteral("message"), QStringLiteral("Bind failed on :80")},
        });
        QCOMPARE(view.eventCount(), 2);

        // Verify error surfacing on failed dashboard refresh
        transport.routes[QStringLiteral("/api/v1/dashboard")] = {
            QByteArrayLiteral("{\"error\":\"server busy\"}"), 503, QStringLiteral("Service Unavailable")
        };
        view.refreshDashboard();
        auto* errorBanner = view.findChild<QFrame*>(QStringLiteral("overviewErrorBanner"));
        QVERIFY(errorBanner != nullptr);
        QVERIFY(!errorBanner->isHidden());
    }

    void listenerDialogValidatesPortAndBindAddress() {
        QString err;
        QVERIFY(!sovereign::ui::ListenerDialog::validateListenerInput(
            QStringLiteral("http-main"), QStringLiteral("0.0.0.0"), 0, &err));
        QVERIFY(!err.isEmpty());

        err.clear();
        QVERIFY(!sovereign::ui::ListenerDialog::validateListenerInput(
            QStringLiteral("http-main"), QStringLiteral("0.0.0.0"), 70000, &err));
        QVERIFY(!err.isEmpty());

        err.clear();
        QVERIFY(!sovereign::ui::ListenerDialog::validateListenerInput(
            QStringLiteral("http-main"), QString(), 8080, &err));
        QVERIFY(!err.isEmpty());

        err.clear();
        QVERIFY(!sovereign::ui::ListenerDialog::validateListenerInput(
            QString(), QStringLiteral("0.0.0.0"), 8080, &err));
        QVERIFY(!err.isEmpty());

        err.clear();
        QVERIFY(sovereign::ui::ListenerDialog::validateListenerInput(
            QStringLiteral("http-main"), QStringLiteral("0.0.0.0"), 8080, &err));
        QVERIFY(err.isEmpty());

        sovereign::ui::ListenerDialog dlg;
        auto* nameEdit = dlg.findChild<QLineEdit*>(QStringLiteral("listenerNameEdit"));
        auto* protoCombo = dlg.findChild<QComboBox*>(QStringLiteral("listenerProtocolCombo"));
        auto* hostEdit = dlg.findChild<QLineEdit*>(QStringLiteral("listenerHostEdit"));
        auto* portSpin = dlg.findChild<QSpinBox*>(QStringLiteral("listenerPortSpin"));
        QVERIFY(nameEdit && protoCombo && hostEdit && portSpin);

        nameEdit->setText(QStringLiteral("http-main"));
        const int httpIdx = protoCombo->findText(QStringLiteral("http"));
        QVERIFY(httpIdx >= 0);
        QCOMPARE(protoCombo->findText(QStringLiteral("ws")), -1);
        QCOMPARE(protoCombo->findText(QStringLiteral("smb")), -1);
        protoCombo->setCurrentIndex(httpIdx);
        hostEdit->setText(QStringLiteral("0.0.0.0"));
        portSpin->setValue(8080);

        const QJsonObject payload = dlg.requestPayload();
        QCOMPARE(payload.value(QStringLiteral("name")).toString(), QStringLiteral("http-main"));
        QCOMPARE(payload.value(QStringLiteral("protocol")).toString(), QStringLiteral("http"));
        QCOMPARE(payload.value(QStringLiteral("host")).toString(), QStringLiteral("0.0.0.0"));
        QCOMPARE(payload.value(QStringLiteral("port")).toInt(), 8080);
    }

    void eventListModelCapsHistoryAndFiltersBySeverity() {
        sovereign::models::EventListModel model;
        sovereign::models::EventFilterProxyModel proxy;
        proxy.setSourceModel(&model);

        for (int i = 0; i < 2500; ++i) {
            sovereign::core::EventItem item;
            item.id = QStringLiteral("evt-%1").arg(i);
            item.level = (i % 10 == 0) ? QStringLiteral("error")
                       : (i % 5 == 0) ? QStringLiteral("warn")
                                      : QStringLiteral("info");
            item.category = QStringLiteral("system");
            item.beaconId = QStringLiteral("b-%1").arg(i % 3);
            item.message = QStringLiteral("Event payload #%1").arg(i);
            item.timestamp = QStringLiteral("2026-12-17T04:00:00Z");
            model.appendEvent(item);
        }

        QCOMPARE(model.rowCount(), sovereign::models::EventListModel::kMaxEvents);
        QVERIFY(model.rowCount() <= 2000);
        // Oldest 500 should have been dropped, so row 0 is evt-500
        QCOMPARE(model.eventAt(0)->id, QStringLiteral("evt-500"));

        proxy.setLevelFilter(QStringLiteral("error"));
        QCOMPARE(proxy.rowCount(), 200);
        for (int r = 0; r < proxy.rowCount(); ++r) {
            const QModelIndex idx = proxy.index(r, sovereign::models::EventListModel::ColLevel);
            QCOMPARE(idx.data(sovereign::models::EventListModel::PillKindRole).value<sovereign::theme::PillKind>(),
                     sovereign::theme::PillKind::Offline);
        }
    }

    void taskTableModelCapsAt5000AndUpserts() {
        sovereign::models::TaskTableModel model;
        QList<sovereign::core::Task> tasks;
        tasks.reserve(5100);
        for (int i = 0; i < 5100; ++i) {
            sovereign::core::Task t;
            t.id = QStringLiteral("t-%1").arg(i);
            t.beaconId = QStringLiteral("b1");
            t.type = QStringLiteral("shell");
            t.command = QStringLiteral("whoami");
            t.status = (i % 2 == 0) ? QStringLiteral("completed") : QStringLiteral("pending");
            t.updatedAt = QStringLiteral("2026-12-17T04:00:00Z");
            tasks.append(t);
        }
        model.setTasks(tasks);
        QCOMPARE(model.rowCount(), sovereign::models::TaskTableModel::kMaxTasks);

        sovereign::core::Task updated;
        updated.id = QStringLiteral("t-5099");
        updated.beaconId = QStringLiteral("b1");
        updated.type = QStringLiteral("shell");
        updated.command = QStringLiteral("whoami");
        updated.status = QStringLiteral("failed");
        updated.output = QStringLiteral("access denied");
        model.upsertTask(updated);
        QCOMPARE(model.rowCount(), sovereign::models::TaskTableModel::kMaxTasks);
        const int row = model.rowForId(QStringLiteral("t-5099"));
        QVERIFY(row >= 0);
        QCOMPARE(model.taskAt(row)->status, QStringLiteral("failed"));
        QCOMPARE(model.index(row, sovereign::models::TaskTableModel::ColStatus)
                     .data(sovereign::models::TaskTableModel::PillKindRole)
                     .value<sovereign::theme::PillKind>(),
                 sovereign::theme::PillKind::Offline);
    }

    void mainWindowMountsAllFourDomainViewsAndSurfacesErrors() {
        sovereign::core::AppState state;
        MockTransport transport;
        sovereign::ui::MainWindow win(&state, &transport);

        win.switchDomain(sovereign::ui::WorkDomain::Overview);
        QVERIFY(win.findChild<sovereign::ui::OverviewView*>() != nullptr);

        win.switchDomain(sovereign::ui::WorkDomain::InfraPayloads);
        auto* infra = win.findChild<sovereign::ui::InfraPayloadsView*>();
        QVERIFY(infra != nullptr);

        win.switchDomain(sovereign::ui::WorkDomain::OpsLoot);
        auto* ops = win.findChild<sovereign::ui::OpsLootView*>();
        QVERIFY(ops != nullptr);

        win.switchDomain(sovereign::ui::WorkDomain::EventsAudit);
        auto* eventsAudit = win.findChild<sovereign::ui::EventsAuditView*>();
        QVERIFY(eventsAudit != nullptr);

        // Verify OpsLootView surfaces errors cleanly
        transport.routes[QStringLiteral("/credentials?format=json")] = {
            QByteArrayLiteral("{\"error\":\"forbidden\"}"), 403, QStringLiteral("Forbidden")
        };
        ops->refreshCredentials();
        auto* opsErr = ops->findChild<QFrame*>(QStringLiteral("opsErrorBanner"));
        QVERIFY(opsErr != nullptr);
        QVERIFY(!opsErr->isHidden());

        // Verify EventsAuditView audit chain verify hits /audit/verify
        transport.routes[QStringLiteral("/audit/verify")] = {
            QByteArrayLiteral("{\"ok\":true,\"checked\":12,\"signature_kind\":\"ed25519\"}"), 200, {}
        };
        eventsAudit->verifyAuditChain();
        bool sawVerify = false;
        for (const auto& req : transport.requests) {
            if (req.method == QLatin1String("GET") && req.path == QLatin1String("/audit/verify")) {
                sawVerify = true;
                break;
            }
        }
        QVERIFY(sawVerify);

        // Verify lazy initial load fired once per domain switch
        auto countGets = [&](const QString& path) {
            int n = 0;
            for (const auto& req : transport.requests) {
                if (req.method == QLatin1String("GET") && req.path == path) ++n;
            }
            return n;
        };
        QCOMPARE(countGets(QStringLiteral("/api/listeners")), 1);
        QCOMPARE(countGets(QStringLiteral("/api/v1/tasks")), 1);
        win.switchDomain(sovereign::ui::WorkDomain::InfraPayloads);
        QCOMPARE(countGets(QStringLiteral("/api/listeners")), 1);
    }

    void profileValidateUsesJsonAndSurfacesDiagnostics() {
        sovereign::core::AppState state;
        MockTransport transport;
        transport.routes[QStringLiteral("/api/generate/profile/validate")] = {
            QByteArrayLiteral("{\"valid\":false,\"diagnostics\":[{\"line\":3,\"message\":\"invalid transform\"}]}"),
            200,
            {}
        };

        sovereign::ui::InfraPayloadsView view(&state, &transport);
        auto* tabs = view.findChild<QTabWidget*>(QStringLiteral("infraTabs"));
        QVERIFY(tabs != nullptr);
        tabs->setCurrentIndex(2);

        auto* editor = view.findChild<QPlainTextEdit*>();
        QVERIFY(editor != nullptr);
        editor->setPlainText(QStringLiteral("set sleeptime \"1000\";"));

        QPushButton* validateBtn = nullptr;
        for (auto* btn : view.findChildren<QPushButton*>()) {
            if (btn->text().contains(QStringLiteral("校验语法"))) {
                validateBtn = btn;
                break;
            }
        }
        QVERIFY(validateBtn != nullptr);
        validateBtn->click();

        bool sawPostJson = false;
        for (const auto& req : transport.requests) {
            if (req.method == QLatin1String("POST_JSON") &&
                req.path == QLatin1String("/api/generate/profile/validate")) {
                sawPostJson = true;
                QCOMPARE(req.jsonBody.toObject().value(QStringLiteral("format")).toString(),
                         QStringLiteral("auto"));
                QCOMPARE(req.jsonBody.toObject().value(QStringLiteral("content")).toString(),
                         QStringLiteral("set sleeptime \"1000\";"));
            }
        }
        QVERIFY(sawPostJson);

        auto* errBanner = view.findChild<QFrame*>(QStringLiteral("infraErrorBanner"));
        auto* errLabel = view.findChild<QLabel*>(QStringLiteral("infraErrorLabel"));
        QVERIFY(errBanner && errLabel);
        QVERIFY(!errBanner->isHidden());
        QVERIFY(errLabel->text().contains(QStringLiteral("invalid transform")));
    }

    void payloadDialogParsesTypesAndCodeAndGatesDownloadOnReady() {
        sovereign::core::AppState state;
        sovereign::core::Listener l;
        l.id = QStringLiteral("1");
        l.name = QStringLiteral("https-main");
        l.protocol = QStringLiteral("https");
        l.host = QStringLiteral("0.0.0.0");
        l.port = 443;
        l.status = QStringLiteral("running");
        state.setListeners({l});

        MockTransport transport;
        transport.routes[QStringLiteral("/generate/one-liner")] = {
            QByteArrayLiteral("{\"download_url\":\"https://127.0.0.1/payloads/1/svc.exe\","
                              "\"types\":[{\"name\":\"PowerShell Download + Exec\","
                              "\"command\":\"powershell -nop -c download-svc\"}]}"),
            200,
            {}
        };
        transport.routes[QStringLiteral("/generate/ps1")] = {
            QByteArrayLiteral("{\"code\":\"powershell -enc AAAA\"}"),
            200,
            {}
        };
        transport.routes[QStringLiteral("/generate/exe")] = {
            QByteArrayLiteral("{\"build_id\":\"b-123\",\"status\":\"building\"}"),
            200,
            {}
        };
        transport.routes[QStringLiteral("/generate/builds/b-123")] = {
            QByteArrayLiteral("{\"build_id\":\"b-123\",\"status\":\"completed\"}"),
            200,
            {}
        };

        sovereign::ui::PayloadDialog dlg(&state, &transport);
        auto* downloadBtn = dlg.findChild<QPushButton*>(QStringLiteral("payloadDownloadBtn"));
        auto* formatCombo = dlg.findChild<QComboBox*>(QStringLiteral("payloadFormatCombo"));
        QVERIFY(downloadBtn && formatCombo);
        QVERIFY(!downloadBtn->isEnabled());

        dlg.generateOneLiner();
        QCOMPARE(dlg.cradleText(), QStringLiteral("powershell -nop -c download-svc"));

        formatCombo->setCurrentText(QStringLiteral("ps1"));
        dlg.generatePayload();
        QCOMPARE(dlg.cradleText(), QStringLiteral("powershell -enc AAAA"));
        QVERIFY(!downloadBtn->isEnabled());

        formatCombo->setCurrentText(QStringLiteral("exe"));
        dlg.generatePayload();
        // While building, download button must remain disabled
        QVERIFY(!downloadBtn->isEnabled());
        // Once build poll reports completed, download button becomes enabled
        QTRY_VERIFY_WITH_TIMEOUT(downloadBtn->isEnabled(), 2500);
    }

    void lootBulkDeleteUsesDownloadTransferPrefix() {
        sovereign::core::AppState state;
        MockTransport transport;
        transport.routes[QStringLiteral("/loot?format=json")] = {
            QByteArrayLiteral("{\"CompletedTransfers\":[{\"id\":42,\"agent_id\":\"b1\","
                              "\"command\":\"/etc/passwd\",\"result\":\"(10 bytes)\","
                              "\"created_at\":\"2026-12-17T04:00:00Z\"}]}"),
            200,
            {}
        };

        sovereign::ui::OpsLootView view(&state, &transport);
        view.refreshLoot();

        auto* tabs = view.findChild<QTabWidget*>(QStringLiteral("opsTabs"));
        QVERIFY(tabs != nullptr);
        tabs->setCurrentIndex(1);

        auto* lootPage = tabs->widget(1);
        auto* lootTable = lootPage->findChild<QTableView*>();
        QVERIFY(lootTable != nullptr);
        QCOMPARE(lootTable->model()->rowCount(), 1);
        lootTable->selectRow(0);

        QPushButton* bulkDelBtn = nullptr;
        for (auto* btn : lootPage->findChildren<QPushButton*>()) {
            if (btn->text().contains(QStringLiteral("批量删除"))) {
                bulkDelBtn = btn;
                break;
            }
        }
        QVERIFY(bulkDelBtn != nullptr);
        bulkDelBtn->click();

        bool sawDelete = false;
        for (const auto& req : transport.requests) {
            if (req.method == QLatin1String("POST_JSON") && req.path == QLatin1String("/loot/bulk-delete")) {
                const QJsonArray ids = req.jsonBody.toObject().value(QStringLiteral("ids")).toArray();
                QCOMPARE(ids.size(), 1);
                QCOMPARE(ids.at(0).toString(), QStringLiteral("download:transfer:42"));
                sawDelete = true;
            }
        }
        QVERIFY(sawDelete);
    }

    void overviewDebouncesTaskUpdatedDashboardRefreshAndEventsGuardsStaleTask() {
        sovereign::core::AppState state;
        MockTransport transport;
        sovereign::ui::OverviewView overview(&state, &transport);

        for (int i = 0; i < 10; ++i) {
            state.handleWsFrame(QStringLiteral("task_updated"), QJsonObject{
                {QStringLiteral("id"), QString::number(i + 1)},
                {QStringLiteral("beacon_id"), QStringLiteral("b1")},
                {QStringLiteral("type"), QStringLiteral("shell")},
                {QStringLiteral("status"), QStringLiteral("completed")},
            });
        }
        // Must not fire 10 immediate /api/v1/dashboard calls on burst WS task updates
        QCOMPARE(transport.requests.size(), 0);

        // Stale task selection guard in EventsAuditView
        transport.deferGets = true;
        transport.routes[QStringLiteral("/api/v1/tasks/t1")] = {
            QByteArrayLiteral("{\"id\":\"t1\",\"beacon_id\":\"b1\",\"type\":\"shell\","
                              "\"status\":\"completed\",\"output\":\"STALE_T1_OUTPUT\"}"),
            200,
            {}
        };

        sovereign::ui::EventsAuditView eventsView(&state, &transport);
        sovereign::core::Task t1;
        t1.id = QStringLiteral("t1");
        t1.beaconId = QStringLiteral("b1");
        t1.type = QStringLiteral("shell");
        t1.status = QStringLiteral("completed");
        sovereign::core::Task t2;
        t2.id = QStringLiteral("t2");
        t2.beaconId = QStringLiteral("b1");
        t2.type = QStringLiteral("shell");
        t2.status = QStringLiteral("completed");
        t2.output = QStringLiteral("CURRENT_T2_OUTPUT");
        eventsView.taskModel()->setTasks({t1, t2});

        auto* tabs = eventsView.findChild<QTabWidget*>(QStringLiteral("eventsAuditTabs"));
        QVERIFY(tabs != nullptr);
        auto* tasksPage = tabs->widget(0);
        auto* tasksTable = tasksPage->findChild<QTableView*>();
        auto* outputEdit = tasksPage->findChild<QPlainTextEdit*>();
        QVERIFY(tasksTable && outputEdit);

        tasksTable->selectRow(0); // triggers deferred GET /api/v1/tasks/t1
        QCOMPARE(transport.deferredGets.size(), 1);
        tasksTable->selectRow(1); // switches selection to t2 (already has output)
        QCOMPARE(outputEdit->toPlainText(), QStringLiteral("CURRENT_T2_OUTPUT"));

        // Flush t1 response after switching to t2; output pane must still display t2's output
        transport.flushDeferredGet(0);
        QCOMPARE(outputEdit->toPlainText(), QStringLiteral("CURRENT_T2_OUTPUT"));
    }
};

QTEST_MAIN(DomainViewsTest)
#include "test_domain_views.moc"
