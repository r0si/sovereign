#include <QApplication>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QMessageBox>

#include "core/app_state.h"
#include "core/models.h"
#include "core/version.h"
#include "net/api_client.h"
#include "net/server_launcher.h"
#include "net/ws_client.h"
#include "ui/dialogs/connect_dialog.h"
#include "ui/main_window.h"
#include "ui/theme/light_palette.h"

namespace {

QList<zshell::core::Listener> parseListenersResponse(const QByteArray& body) {
    QJsonParseError err{};
    const QJsonDocument doc = QJsonDocument::fromJson(body, &err);
    if (err.error != QJsonParseError::NoError || doc.isNull()) {
        return {};
    }

    QJsonArray arr;
    if (doc.isArray()) {
        arr = doc.array();
    } else if (doc.isObject()) {
        const QJsonObject root = doc.object();
        const QJsonValue dataVal = root.value(QStringLiteral("data"));
        if (dataVal.isArray()) {
            arr = dataVal.toArray();
        } else if (dataVal.isObject() && dataVal.toObject().value(QStringLiteral("listeners")).isArray()) {
            arr = dataVal.toObject().value(QStringLiteral("listeners")).toArray();
        } else if (root.value(QStringLiteral("listeners")).isArray()) {
            arr = root.value(QStringLiteral("listeners")).toArray();
        }
    }

    QList<zshell::core::Listener> out;
    out.reserve(arr.size());
    for (const QJsonValue& item : arr) {
        if (item.isObject()) {
            out.append(zshell::core::Listener::fromJson(item.toObject()));
        }
    }
    return out;
}

void hydrateInitialState(zshell::net::ApiClient& api, zshell::core::AppState& state) {
    api.get(QStringLiteral("/api/agents"),
            [&state](const QByteArray& body, int status, const QString& err) {
                if (err.isEmpty() && status >= 200 && status < 300) {
                    state.setBeacons(zshell::core::parseBeaconsResponse(body));
                }
            });

    api.get(QStringLiteral("/api/listeners"),
            [&state](const QByteArray& body, int status, const QString& err) {
                if (err.isEmpty() && status >= 200 && status < 300) {
                    state.setListeners(parseListenersResponse(body));
                }
            });
}

} // namespace

int main(int argc, char* argv[]) {
    QApplication app(argc, argv);
    app.setQuitOnLastWindowClosed(false);
    app.setOrganizationName(QStringLiteral("Zshell"));
    app.setApplicationName(QStringLiteral("ZshellQt"));
    app.setApplicationVersion(zshell::appVersion());

    zshell::theme::applyLightTheme(app);

    zshell::core::AppState state;
    zshell::net::ApiClient api;
    zshell::net::ServerLauncher launcher;
    zshell::net::WsClient ws(&api);

    QObject::connect(&ws, &zshell::net::WsClient::connected, &state, [&]() {
        state.setConnectionMeta(api.baseUrl().toString(), true, state.wsLatencyMs());
    });
    QObject::connect(&ws, &zshell::net::WsClient::disconnected, &state, [&]() {
        state.setConnectionMeta(api.baseUrl().toString(), false, -1);
    });
    QObject::connect(&ws, &zshell::net::WsClient::latencyMeasured, &state, [&](int rttMs) {
        state.setConnectionMeta(api.baseUrl().toString(), ws.isConnected(), rttMs);
    });
    QObject::connect(&ws, &zshell::net::WsClient::frameReceived,
                     &state, &zshell::core::AppState::handleWsFrame);

    {
        zshell::ui::ConnectDialog initialDialog(&api, &launcher);
        if (initialDialog.exec() != QDialog::Accepted) {
            launcher.stopGracefully();
            return 0;
        }
    }

    state.setConnectionMeta(api.baseUrl().toString(), false, -1);
    ws.connectToServer(api.baseUrl());
    hydrateInitialState(api, state);

    zshell::ui::MainWindow window(&state, &api, &launcher);

    bool reconnectDialogOpen = false;
    auto openSwitchDialog = [&](bool sessionExpiredPrompt) {
        if (reconnectDialogOpen) {
            return;
        }
        reconnectDialogOpen = true;
        if (sessionExpiredPrompt) {
            QMessageBox::warning(&window,
                                 QObject::tr("会话已过期"),
                                 QObject::tr("当前会话认证已失效，请重新登录或切换服务器。"));
        }
        zshell::ui::ConnectDialog dlg(&api, &launcher, &window);
        if (dlg.exec() == QDialog::Accepted) {
            ws.disconnectFromServer();
            if (!dlg.isLocalManaged() && launcher.isRunning()) {
                launcher.stopGracefully();
            }
            state.resetForServerSwitch();
            window.resetForServerSwitch();
            state.setConnectionMeta(api.baseUrl().toString(), false, -1);
            ws.connectToServer(api.baseUrl());
            hydrateInitialState(api, state);
        }
        reconnectDialogOpen = false;
    };

    QObject::connect(&window, &zshell::ui::MainWindow::switchServerRequested,
                     &window, [&]() { openSwitchDialog(false); });
    QObject::connect(&api, &zshell::net::TransportIface::sessionExpired,
                     &window, [&]() { openSwitchDialog(true); });
    QObject::connect(&app, &QCoreApplication::aboutToQuit,
                     &launcher, [&]() { launcher.stopGracefully(); });

    window.show();
    return app.exec();
}
