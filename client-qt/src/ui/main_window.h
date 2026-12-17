#pragma once

#include "core/models.h"

#include <QHash>
#include <QMainWindow>
#include <QPointer>
#include <QString>
#include <QSystemTrayIcon>
#include <array>
#include <functional>
#include <optional>

class QAction;
class QButtonGroup;
class QCloseEvent;
class QDockWidget;
class QLabel;
class QMenu;
class QPushButton;
class QShortcut;
class QStackedWidget;
class QTabWidget;
class QToolButton;
class QWidget;

namespace sovereign::core {
class AppState;
}

namespace sovereign::net {
class ServerLauncher;
class TransportIface;
}

namespace sovereign::ui {

class AiSettingsView;
class BeaconInspectorDrawer;
class CommandPalette;
class EventsAuditView;
class InfraPayloadsView;
class OpsLootView;
class OverviewView;
class SessionsView;
class TopologyView;

enum class WorkDomain {
    Overview = 0,
    Sessions = 1,
    InfraPayloads = 2,
    OpsLoot = 3,
    EventsAudit = 4,
    AiSettings = 5,
};

class MainWindow : public QMainWindow {
    Q_OBJECT

public:
    static constexpr int kNavCollapsedWidth = 56;
    static constexpr int kNavExpandedWidth = 184;
    static constexpr int kInspectorWidth = 320;
    static constexpr int kStatusBarHeight = 28;

    explicit MainWindow(core::AppState* state,
                        net::TransportIface* api,
                        net::ServerLauncher* launcher = nullptr,
                        QWidget* parent = nullptr);
    ~MainWindow() override;

    void setDomainWidget(WorkDomain domain, QWidget* widget);
    void switchDomain(WorkDomain domain);
    WorkDomain currentDomain() const { return m_currentDomain; }

    void openWorkspaceTab(const QString& key, const QString& title, QWidget* widget);
    bool hasWorkspaceTab(const QString& key) const;
    int workspaceTabCount() const;
    QString activeWorkspaceTabKey() const;

    void setInspectorWidget(QWidget* widget);
    void setInspectorVisible(bool visible);

    SessionsView* sessionsView() const;
    TopologyView* topologyView() const;
    BeaconInspectorDrawer* beaconInspector() const;

    void setTrayEnabledForTesting(bool enabled);
    void resetForServerSwitch();
    void quitApplication();
    void setShutdownCallback(std::function<void()> cb);

public slots:
    void openCommandPalette();
    void toggleNavExpanded();

signals:
    void domainChanged(sovereign::ui::WorkDomain domain);
    void switchServerRequested();
    void beaconSelected(const QString& beaconId);
    void workspaceOpenRequested(const QString& kind, const sovereign::core::Beacon& beacon);

protected:
    void closeEvent(QCloseEvent* event) override;

private slots:
    void onWorkspaceTabCloseRequested(int index);
    void onTrayActivated(QSystemTrayIcon::ActivationReason reason);
    void onNewBeaconArrived(const sovereign::core::Beacon& beacon);
    void onPaletteEntryActivated(const QString& id);
    void refreshStatusBar();

private:
    void setupUi();
    void setupNavRail(QWidget* parentLayoutHost);
    void setupDocks();
    void setupStatusBar();
    void setupTrayIcon();
    void setupShortcuts();
    void updateNavRailAppearance();
    bool isTrayActive() const;
    void saveLayoutSettings();
    void restoreLayoutSettings();
    void invokeShutdownOnce();
    void openBeaconWorkspace(const QString& kind, const core::Beacon& beacon);
    QWidget* createDomainPlaceholder(WorkDomain domain) const;

    core::AppState* m_state = nullptr;
    net::TransportIface* m_api = nullptr;
    net::ServerLauncher* m_launcher = nullptr;

    WorkDomain m_currentDomain = WorkDomain::Overview;
    bool m_navExpanded = false;
    bool m_forceQuit = false;
    bool m_shutdownInvoked = false;
    std::optional<bool> m_trayEnabledOverride;
    std::function<void()> m_shutdownCallback;

    QWidget* m_navRail = nullptr;
    QButtonGroup* m_navButtonGroup = nullptr;
    std::array<QToolButton*, 6> m_navButtons{};
    QToolButton* m_paletteButton = nullptr;
    QToolButton* m_navToggleButton = nullptr;
    QStackedWidget* m_domainStack = nullptr;

    QDockWidget* m_workspaceDock = nullptr;
    QTabWidget* m_workspaceTabs = nullptr;
    QHash<QString, QPointer<QWidget>> m_workspaceTabWidgets;

    QDockWidget* m_inspectorDock = nullptr;
    QPointer<OverviewView> m_overviewView;
    QPointer<SessionsView> m_sessionsView;
    QPointer<TopologyView> m_topologyView;
    QPointer<InfraPayloadsView> m_infraView;
    QPointer<OpsLootView> m_opsView;
    QPointer<EventsAuditView> m_eventsAuditView;
    QPointer<AiSettingsView> m_aiSettingsView;
    QPointer<BeaconInspectorDrawer> m_beaconInspector;
    std::array<bool, 6> m_domainInitialized{};

    QLabel* m_tlsIconLabel = nullptr;
    QLabel* m_serverUrlLabel = nullptr;
    QLabel* m_wsDotLabel = nullptr;
    QLabel* m_wsStatusLabel = nullptr;
    QLabel* m_beaconCountLabel = nullptr;
    QLabel* m_listenerCountLabel = nullptr;
    QPushButton* m_switchServerBtn = nullptr;

    QSystemTrayIcon* m_trayIcon = nullptr;
    QMenu* m_trayMenu = nullptr;
    QAction* m_trayShowAction = nullptr;
    QAction* m_trayQuitAction = nullptr;

    QShortcut* m_paletteShortcut = nullptr;
    CommandPalette* m_commandPalette = nullptr;
};

} // namespace sovereign::ui
