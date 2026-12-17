#include <QtTest/QtTest>

#include <QApplication>
#include <QComboBox>
#include <QFrame>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QLabel>
#include <QLineEdit>
#include <QPushButton>
#include <QSettings>
#include <QSignalSpy>
#include <QSpinBox>
#include <QStandardPaths>
#include <QTabWidget>
#include <QTableView>
#include <QTemporaryDir>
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
        if (cb) {
            if (routes.contains(path)) {
                const auto& r = routes[path];
                cb(r.body, r.status, r.error);
            } else {
                cb(defaultGetBody, defaultGetStatus, defaultGetError);
            }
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

    QHash<QString, RouteReply> routes;
    QByteArray defaultGetBody = QByteArrayLiteral("{}");
    int defaultGetStatus = 200;
    QString defaultGetError;
    int defaultPostStatus = 200;
    QString defaultPostError;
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
    }
};

QTEST_MAIN(DomainViewsTest)
#include "test_domain_views.moc"
