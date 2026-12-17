#include "ui/main_window.h"

#include "core/app_state.h"
#include "core/version.h"
#include "net/server_launcher.h"
#include "net/transport_iface.h"
#include "ui/dialogs/command_palette.h"
#include "ui/theme/svg_icon_provider.h"
#include "ui/theme/theme_tokens.h"
#include "ui/views/ai_settings_view.h"
#include "ui/views/beacon_inspector_drawer.h"
#include "ui/views/events_audit_view.h"
#include "ui/views/infra_payloads_view.h"
#include "ui/views/ops_loot_view.h"
#include "ui/views/overview_view.h"
#include "ui/views/sessions_view.h"
#include "ui/views/topology_view.h"
#include "ui/workspaces/beacon_manage_workspace.h"
#include "ui/workspaces/file_browser_workspace.h"
#include "ui/workspaces/process_tree_workspace.h"
#include "ui/workspaces/remote_desktop_workspace.h"
#include "ui/workspaces/terminal_workspace.h"

#include <QAction>
#include <QButtonGroup>
#include <QCloseEvent>
#include <QCoreApplication>
#include <QDockWidget>
#include <QFrame>
#include <QHBoxLayout>
#include <QKeySequence>
#include <QLabel>
#include <QMenu>
#include <QPushButton>
#include <QSettings>
#include <QShortcut>
#include <QStackedWidget>
#include <QStatusBar>
#include <QTabWidget>
#include <QToolButton>
#include <QUrl>
#include <QVBoxLayout>

namespace sovereign::ui {
namespace {

constexpr const char kSettingsOrg[] = "Sovereign";
constexpr const char kSettingsApp[] = "SovereignQt";

struct DomainMeta {
    WorkDomain domain;
    const char* id;
    const char* iconName;
    const char* title;
    const char* description;
};

const std::array<DomainMeta, 6>& domainMetas() {
    static const std::array<DomainMeta, 6> kMetas{{
        {WorkDomain::Overview, "domain:overview", "overview", QT_TR_NOOP("总览"), QT_TR_NOOP("全局态势指标、活跃会话与监听状态")},
        {WorkDomain::Sessions, "domain:sessions", "sessions", QT_TR_NOOP("会话"), QT_TR_NOOP("Beacon 列表、拓扑关系与任务控制台")},
        {WorkDomain::InfraPayloads, "domain:infra", "infra", QT_TR_NOOP("监听与载荷"), QT_TR_NOOP("监听器管理、Profile 与载荷生成器")},
        {WorkDomain::OpsLoot, "domain:ops", "ops", QT_TR_NOOP("后渗透与战果"), QT_TR_NOOP("凭据库、战果收集、BOF 与横向枢轴")},
        {WorkDomain::EventsAudit, "domain:events", "events", QT_TR_NOOP("事件与审计"), QT_TR_NOOP("实时事件流、不可篡改审计链与报告")},
        {WorkDomain::AiSettings, "domain:ai", "ai", QT_TR_NOOP("AI 与设置"), QT_TR_NOOP("AI 控制台、工具审批与系统设置")},
    }};
    return kMetas;
}

const DomainMeta& metaForDomain(WorkDomain domain) {
    const auto idx = static_cast<size_t>(domain);
    const auto& metas = domainMetas();
    if (idx < metas.size()) {
        return metas[idx];
    }
    return metas[0];
}

QFrame* makeStatusSeparator(QWidget* parent) {
    auto* sep = new QFrame(parent);
    sep->setFrameShape(QFrame::VLine);
    sep->setFixedHeight(14);
    sep->setStyleSheet(QStringLiteral("color: #D1D5DB;"));
    return sep;
}

} // namespace

MainWindow::MainWindow(core::AppState* state,
                       net::TransportIface* api,
                       net::ServerLauncher* launcher,
                       QWidget* parent)
    : QMainWindow(parent),
      m_state(state),
      m_api(api),
      m_launcher(launcher) {
    setWindowTitle(QStringLiteral("Sovereign Console %1").arg(sovereign::appVersion()));
    setMinimumSize(960, 620);

    setupUi();
    setupDocks();
    setupStatusBar();
    setupTrayIcon();
    setupShortcuts();

    if (m_state) {
        connect(m_state, &core::AppState::beaconsReset, this, &MainWindow::refreshStatusBar);
        connect(m_state, &core::AppState::beaconUpserted, this, &MainWindow::refreshStatusBar);
        connect(m_state, &core::AppState::beaconUpserted, this, [this](const core::Beacon& beacon) {
            if (m_beaconInspector && m_beaconInspector->hasBeacon() &&
                m_beaconInspector->currentBeacon().id == beacon.id) {
                m_beaconInspector->refreshBeacon(beacon);
            }
        });
        connect(m_state, &core::AppState::beaconRemoved, this, &MainWindow::refreshStatusBar);
        connect(m_state, &core::AppState::beaconRemoved, this, [this](const QString& id) {
            if (m_beaconInspector && m_beaconInspector->hasBeacon() &&
                m_beaconInspector->currentBeacon().id == id) {
                m_beaconInspector->clear();
                setInspectorVisible(false);
            }
        });
        connect(m_state, &core::AppState::listenersChanged, this, &MainWindow::refreshStatusBar);
        connect(m_state, &core::AppState::connectionMetaChanged, this, &MainWindow::refreshStatusBar);
        connect(m_state, &core::AppState::newBeaconArrived, this, &MainWindow::onNewBeaconArrived);

        auto syncTopology = [this]() {
            if (m_state && m_topologyView) {
                m_topologyView->syncGraph(m_state->listeners(), m_state->beacons());
            }
        };
        connect(m_state, &core::AppState::beaconsReset, this, syncTopology);
        connect(m_state, &core::AppState::beaconUpserted, this, syncTopology);
        connect(m_state, &core::AppState::beaconRemoved, this, syncTopology);
        connect(m_state, &core::AppState::listenersChanged, this, syncTopology);
        syncTopology();
    }

    restoreLayoutSettings();
    switchDomain(m_currentDomain);
    refreshStatusBar();
}

MainWindow::~MainWindow() = default;

void MainWindow::setupUi() {
    auto* centralHost = new QWidget(this);
    centralHost->setProperty("surface", QStringLiteral("canvas"));

    auto* rootLayout = new QHBoxLayout(centralHost);
    rootLayout->setContentsMargins(0, 0, 0, 0);
    rootLayout->setSpacing(0);

    setupNavRail(centralHost);
    rootLayout->addWidget(m_navRail);

    m_domainStack = new QStackedWidget(centralHost);
    m_domainStack->setObjectName(QStringLiteral("domainStack"));
    for (const DomainMeta& meta : domainMetas()) {
        m_domainStack->addWidget(createDomainPlaceholder(meta.domain));
    }

    m_sessionsView = new SessionsView(m_state, m_api, this);
    connect(m_sessionsView, &SessionsView::beaconSelected, this, [this](const core::Beacon& beacon) {
        if (m_beaconInspector) {
            m_beaconInspector->setBeacon(beacon);
            if (m_inspectorDock->widget() == m_beaconInspector) {
                setInspectorVisible(true);
            }
        }
    });
    connect(m_sessionsView, &SessionsView::openWorkspaceRequested,
            this, &MainWindow::openBeaconWorkspace);

    m_topologyView = new TopologyView(this);
    m_sessionsView->setTopologyWidget(m_topologyView);
    connect(m_topologyView, &TopologyView::openWorkspaceRequested,
            this, &MainWindow::openBeaconWorkspace);
    connect(m_topologyView, &TopologyView::beaconSelected, this, [this](const core::Beacon& beacon) {
        if (m_beaconInspector) {
            m_beaconInspector->setBeacon(beacon);
            if (m_inspectorDock && m_inspectorDock->widget() == m_beaconInspector) {
                setInspectorVisible(true);
            }
        }
    });

    setDomainWidget(WorkDomain::Sessions, m_sessionsView);

    m_overviewView = new OverviewView(m_state, m_api, this);
    connect(m_overviewView, &OverviewView::openTerminalRequested, this, [this](const core::Beacon& beacon) {
        switchDomain(WorkDomain::Sessions);
        if (m_sessionsView) {
            m_sessionsView->selectBeaconById(beacon.id);
        }
        openBeaconWorkspace(QStringLiteral("terminal"), beacon);
    });
    setDomainWidget(WorkDomain::Overview, m_overviewView);

    m_infraView = new InfraPayloadsView(m_state, m_api, this);
    setDomainWidget(WorkDomain::InfraPayloads, m_infraView);

    m_opsView = new OpsLootView(m_state, m_api, this);
    setDomainWidget(WorkDomain::OpsLoot, m_opsView);

    m_eventsAuditView = new EventsAuditView(m_state, m_api, this);
    setDomainWidget(WorkDomain::EventsAudit, m_eventsAuditView);

    m_aiSettingsView = new AiSettingsView(m_state, m_api, this);
    setDomainWidget(WorkDomain::AiSettings, m_aiSettingsView);

    rootLayout->addWidget(m_domainStack, 1);

    setCentralWidget(centralHost);
}

void MainWindow::setupNavRail(QWidget* parent) {
    m_navRail = new QWidget(parent);
    m_navRail->setObjectName(QStringLiteral("navRail"));
    m_navRail->setProperty("surface", QStringLiteral("chrome"));

    auto* navLayout = new QVBoxLayout(m_navRail);
    navLayout->setContentsMargins(6, 10, 6, 10);
    navLayout->setSpacing(4);

    // Brand lockup: monogram tile + wordmark (wordmark collapses with the rail).
    auto* brand = new QFrame(m_navRail);
    brand->setObjectName(QStringLiteral("navBrand"));
    auto* brandLayout = new QHBoxLayout(brand);
    brandLayout->setContentsMargins(4, 2, 4, 8);
    brandLayout->setSpacing(8);

    auto* markHost = new QWidget(brand);
    markHost->setFixedWidth(36);
    auto* markLayout = new QHBoxLayout(markHost);
    markLayout->setContentsMargins(0, 0, 0, 0);
    markLayout->setAlignment(Qt::AlignCenter);
    auto* mark = new QLabel(QStringLiteral("S"), markHost);
    mark->setObjectName(QStringLiteral("navBrandMark"));
    mark->setAlignment(Qt::AlignCenter);
    mark->setFixedSize(28, 28);
    markLayout->addWidget(mark);
    brandLayout->addWidget(markHost);

    auto* brandText = new QWidget(brand);
    brandText->setObjectName(QStringLiteral("navBrandText"));
    auto* brandTextLayout = new QVBoxLayout(brandText);
    brandTextLayout->setContentsMargins(0, 0, 0, 0);
    brandTextLayout->setSpacing(0);
    auto* brandTitle = new QLabel(QStringLiteral("Sovereign"), brandText);
    brandTitle->setObjectName(QStringLiteral("navBrandTitle"));
    brandTextLayout->addWidget(brandTitle);
    auto* brandCaption = new QLabel(tr("操作控制台"), brandText);
    brandCaption->setObjectName(QStringLiteral("navBrandCaption"));
    QFont captionFont = theme::Tokens::uiFont(7.5);
    captionFont.setWeight(QFont::DemiBold);
    captionFont.setLetterSpacing(QFont::AbsoluteSpacing, 1.1);
    brandCaption->setFont(captionFont);
    brandTextLayout->addWidget(brandCaption);
    brandLayout->addWidget(brandText, 1);
    navLayout->addWidget(brand);

    auto* sectionLabel = new QLabel(tr("工作域"), m_navRail);
    sectionLabel->setObjectName(QStringLiteral("navSectionLabel"));
    sectionLabel->setContentsMargins(8, 6, 0, 2);
    navLayout->addWidget(sectionLabel);

    m_navButtonGroup = new QButtonGroup(this);
    m_navButtonGroup->setExclusive(true);

    const auto& metas = domainMetas();
    for (size_t i = 0; i < metas.size(); ++i) {
        const DomainMeta& meta = metas[i];
        auto* btn = new QToolButton(m_navRail);
        btn->setProperty("navItem", true);
        btn->setCheckable(true);
        btn->setText(tr(meta.title));
        btn->setToolTip(tr(meta.title));
        btn->setIconSize(QSize(20, 20));
        btn->setSizePolicy(QSizePolicy::Expanding, QSizePolicy::Fixed);
        btn->setFixedHeight(40);
        m_navButtonGroup->addButton(btn, static_cast<int>(i));
        navLayout->addWidget(btn);
        m_navButtons[i] = btn;

        const WorkDomain domain = meta.domain;
        connect(btn, &QToolButton::clicked, this, [this, domain]() {
            switchDomain(domain);
        });
    }

    navLayout->addStretch(1);

    auto* divider = new QFrame(m_navRail);
    divider->setObjectName(QStringLiteral("navDivider"));
    divider->setFixedHeight(1);
    navLayout->addWidget(divider);
    navLayout->addSpacing(2);

    m_paletteButton = new QToolButton(m_navRail);
    m_paletteButton->setProperty("navItem", true);
    m_paletteButton->setIcon(theme::svgIcon(QStringLiteral("search"), theme::Tokens::textSecondary, 18));
    m_paletteButton->setIconSize(QSize(18, 18));
    m_paletteButton->setText(tr("命令面板 (Ctrl+K)"));
    m_paletteButton->setToolTip(tr("命令面板 (Ctrl+K)"));
    m_paletteButton->setSizePolicy(QSizePolicy::Expanding, QSizePolicy::Fixed);
    m_paletteButton->setFixedHeight(36);
    connect(m_paletteButton, &QToolButton::clicked, this, &MainWindow::openCommandPalette);
    navLayout->addWidget(m_paletteButton);

    m_navToggleButton = new QToolButton(m_navRail);
    m_navToggleButton->setProperty("navItem", true);
    m_navToggleButton->setIcon(theme::svgIcon(QStringLiteral("panel-expand"), theme::Tokens::textSecondary, 18));
    m_navToggleButton->setIconSize(QSize(18, 18));
    m_navToggleButton->setText(tr("展开导航"));
    m_navToggleButton->setToolTip(tr("展开 / 收起导航栏"));
    m_navToggleButton->setSizePolicy(QSizePolicy::Expanding, QSizePolicy::Fixed);
    m_navToggleButton->setFixedHeight(36);
    connect(m_navToggleButton, &QToolButton::clicked, this, &MainWindow::toggleNavExpanded);
    navLayout->addWidget(m_navToggleButton);

    updateNavRailAppearance();
}

void MainWindow::setupDocks() {
    m_workspaceDock = new QDockWidget(tr("交互工作区"), this);
    m_workspaceDock->setObjectName(QStringLiteral("workspaceDock"));
    m_workspaceDock->setAllowedAreas(Qt::BottomDockWidgetArea | Qt::TopDockWidgetArea);
    m_workspaceDock->setFeatures(QDockWidget::DockWidgetClosable |
                                 QDockWidget::DockWidgetMovable |
                                 QDockWidget::DockWidgetFloatable);

    m_workspaceTabs = new QTabWidget(m_workspaceDock);
    m_workspaceTabs->setObjectName(QStringLiteral("workspaceTabs"));
    m_workspaceTabs->setTabsClosable(true);
    m_workspaceTabs->setMovable(true);
    m_workspaceTabs->setDocumentMode(true);
    connect(m_workspaceTabs, &QTabWidget::tabCloseRequested,
            this, &MainWindow::onWorkspaceTabCloseRequested);

    m_workspaceDock->setWidget(m_workspaceTabs);
    addDockWidget(Qt::BottomDockWidgetArea, m_workspaceDock);
    m_workspaceDock->hide();

    m_inspectorDock = new QDockWidget(tr("详情检查器"), this);
    m_inspectorDock->setObjectName(QStringLiteral("inspectorDrawer"));
    m_inspectorDock->setAllowedAreas(Qt::RightDockWidgetArea | Qt::LeftDockWidgetArea);
    m_inspectorDock->setFeatures(QDockWidget::DockWidgetClosable |
                                 QDockWidget::DockWidgetMovable |
                                 QDockWidget::DockWidgetFloatable);
    m_inspectorDock->setMinimumWidth(280);

    m_beaconInspector = new BeaconInspectorDrawer(m_api, m_inspectorDock);
    auto wireInspectorAction = [this](const QString& kind, const QString& id) {
        if (!m_state) {
            return;
        }
        if (const auto beacon = m_state->beaconById(id)) {
            openBeaconWorkspace(kind, *beacon);
        }
    };
    connect(m_beaconInspector, &BeaconInspectorDrawer::openTerminalRequested, this, [wireInspectorAction](const QString& id) {
        wireInspectorAction(QStringLiteral("terminal"), id);
    });
    connect(m_beaconInspector, &BeaconInspectorDrawer::openFilesRequested, this, [wireInspectorAction](const QString& id) {
        wireInspectorAction(QStringLiteral("files"), id);
    });
    connect(m_beaconInspector, &BeaconInspectorDrawer::openProcessRequested, this, [wireInspectorAction](const QString& id) {
        wireInspectorAction(QStringLiteral("process"), id);
    });
    connect(m_beaconInspector, &BeaconInspectorDrawer::openScreenRequested, this, [wireInspectorAction](const QString& id) {
        wireInspectorAction(QStringLiteral("screen"), id);
    });
    connect(m_beaconInspector, &BeaconInspectorDrawer::openManageRequested, this, [wireInspectorAction](const QString& id) {
        wireInspectorAction(QStringLiteral("manage"), id);
    });

    m_inspectorDock->setWidget(m_beaconInspector);
    addDockWidget(Qt::RightDockWidgetArea, m_inspectorDock);
    m_inspectorDock->hide();
}

void MainWindow::setupStatusBar() {
    QStatusBar* sb = statusBar();
    sb->setFixedHeight(kStatusBarHeight);
    sb->setSizeGripEnabled(false);

    auto* container = new QWidget(sb);
    auto* layout = new QHBoxLayout(container);
    layout->setContentsMargins(10, 0, 10, 0);
    layout->setSpacing(10);

    m_tlsIconLabel = new QLabel(container);
    m_tlsIconLabel->setFixedSize(14, 14);
    layout->addWidget(m_tlsIconLabel);

    m_serverUrlLabel = new QLabel(tr("未连接"), container);
    m_serverUrlLabel->setProperty("role", QStringLiteral("secondary"));
    m_serverUrlLabel->setFont(theme::Tokens::monoFont(8.5));
    layout->addWidget(m_serverUrlLabel);

    layout->addWidget(makeStatusSeparator(container));

    m_wsDotLabel = new QLabel(container);
    m_wsDotLabel->setFixedSize(8, 8);
    layout->addWidget(m_wsDotLabel);

    m_wsStatusLabel = new QLabel(tr("WS 离线"), container);
    m_wsStatusLabel->setProperty("role", QStringLiteral("secondary"));
    layout->addWidget(m_wsStatusLabel);

    layout->addWidget(makeStatusSeparator(container));

    m_beaconCountLabel = new QLabel(tr("在线 Beacon: 0"), container);
    m_beaconCountLabel->setProperty("role", QStringLiteral("statusValue"));
    layout->addWidget(m_beaconCountLabel);

    layout->addWidget(makeStatusSeparator(container));

    m_listenerCountLabel = new QLabel(tr("监听: 0"), container);
    m_listenerCountLabel->setProperty("role", QStringLiteral("statusValue"));
    layout->addWidget(m_listenerCountLabel);

    layout->addStretch(1);

    m_switchServerBtn = new QPushButton(tr("切换服务器"), container);
    m_switchServerBtn->setObjectName(QStringLiteral("statusSwitchServerBtn"));
    m_switchServerBtn->setProperty("variant", QStringLiteral("status"));
    m_switchServerBtn->setFixedHeight(20);
    connect(m_switchServerBtn, &QPushButton::clicked, this, &MainWindow::switchServerRequested);
    layout->addWidget(m_switchServerBtn);

    sb->addWidget(container, 1);
}

void MainWindow::setupTrayIcon() {
    m_trayMenu = new QMenu(this);
    m_trayShowAction = m_trayMenu->addAction(tr("显示主窗口"));
    m_trayMenu->addSeparator();
    m_trayQuitAction = m_trayMenu->addAction(tr("退出"));

    connect(m_trayShowAction, &QAction::triggered, this, [this]() {
        showNormal();
        raise();
        activateWindow();
    });
    connect(m_trayQuitAction, &QAction::triggered, this, &MainWindow::quitApplication);

    m_trayIcon = new QSystemTrayIcon(this);
    m_trayIcon->setIcon(theme::svgIcon(QStringLiteral("overview"), theme::Tokens::accent, 18));
    m_trayIcon->setToolTip(tr("Sovereign Console"));
    m_trayIcon->setContextMenu(m_trayMenu);
    connect(m_trayIcon, &QSystemTrayIcon::activated, this, &MainWindow::onTrayActivated);

    if (QSystemTrayIcon::isSystemTrayAvailable()) {
        m_trayIcon->show();
    }
}

void MainWindow::setupShortcuts() {
    m_paletteShortcut = new QShortcut(QKeySequence(Qt::CTRL | Qt::Key_K), this);
    m_paletteShortcut->setContext(Qt::WindowShortcut);
    connect(m_paletteShortcut, &QShortcut::activated, this, &MainWindow::openCommandPalette);
}

void MainWindow::setDomainWidget(WorkDomain domain, QWidget* widget) {
    const int idx = static_cast<int>(domain);
    if (idx < 0 || idx >= m_domainStack->count()) {
        return;
    }

    QWidget* replacement = widget ? widget : createDomainPlaceholder(domain);
    QWidget* oldWidget = m_domainStack->widget(idx);
    if (oldWidget == replacement) {
        return;
    }

    m_domainStack->removeWidget(oldWidget);
    if (oldWidget) {
        oldWidget->deleteLater();
    }
    m_domainStack->insertWidget(idx, replacement);
    m_domainStack->setCurrentIndex(static_cast<int>(m_currentDomain));
}

void MainWindow::switchDomain(WorkDomain domain) {
    const int idx = static_cast<int>(domain);
    if (idx < 0 || idx >= m_domainStack->count()) {
        return;
    }

    const bool changed = (m_currentDomain != domain);
    m_currentDomain = domain;
    m_domainStack->setCurrentIndex(idx);

    if (QToolButton* btn = m_navButtons[static_cast<size_t>(idx)]) {
        btn->setChecked(true);
    }
    updateNavRailAppearance();

    if (!m_domainInitialized[static_cast<size_t>(idx)]) {
        m_domainInitialized[static_cast<size_t>(idx)] = true;
        switch (domain) {
        case WorkDomain::Overview:
            if (m_overviewView) m_overviewView->refreshDashboard();
            break;
        case WorkDomain::InfraPayloads:
            if (m_infraView) {
                m_infraView->refreshListeners();
                m_infraView->refreshBuilds();
                m_infraView->refreshProfiles();
            }
            break;
        case WorkDomain::OpsLoot:
            if (m_opsView) {
                m_opsView->refreshCredentials();
                m_opsView->refreshLoot();
                m_opsView->refreshBofs();
                m_opsView->refreshPivoting();
                m_opsView->refreshOpsecRules();
            }
            break;
        case WorkDomain::EventsAudit:
            if (m_eventsAuditView) {
                m_eventsAuditView->refreshTasks();
                m_eventsAuditView->refreshAuditLogs();
            }
            break;
        case WorkDomain::Sessions:
            break;
        case WorkDomain::AiSettings:
            if (m_aiSettingsView) {
                m_aiSettingsView->refreshAll();
            }
            break;
        }
    }

    if (changed) {
        emit domainChanged(domain);
    }
}

void MainWindow::openWorkspaceTab(const QString& key, const QString& title, QWidget* widget) {
    if (key.isEmpty()) {
        return;
    }

    if (const QPointer<QWidget> existing = m_workspaceTabWidgets.value(key)) {
        if (m_workspaceTabs->indexOf(existing) >= 0) {
            m_workspaceTabs->setCurrentWidget(existing);
            m_workspaceDock->show();
            m_workspaceDock->raise();
            existing->setFocus();
            return;
        }
        m_workspaceTabWidgets.remove(key);
    }

    if (!widget) {
        return;
    }

    widget->setProperty("workspaceKey", key);
    const int idx = m_workspaceTabs->addTab(widget, title);
    m_workspaceTabWidgets.insert(key, widget);
    m_workspaceTabs->setCurrentIndex(idx);
    m_workspaceDock->show();
    m_workspaceDock->raise();
    widget->setFocus();
}

bool MainWindow::hasWorkspaceTab(const QString& key) const {
    if (key.isEmpty() || !m_workspaceTabs) {
        return false;
    }
    const QPointer<QWidget> existing = m_workspaceTabWidgets.value(key);
    return existing && m_workspaceTabs->indexOf(existing) >= 0;
}

int MainWindow::workspaceTabCount() const {
    return m_workspaceTabs ? m_workspaceTabs->count() : 0;
}

QString MainWindow::activeWorkspaceTabKey() const {
    if (!m_workspaceTabs) {
        return {};
    }
    QWidget* current = m_workspaceTabs->currentWidget();
    return current ? current->property("workspaceKey").toString() : QString();
}

void MainWindow::setInspectorWidget(QWidget* widget) {
    QWidget* oldWidget = m_inspectorDock->widget();
    if (oldWidget && oldWidget != widget) {
        oldWidget->deleteLater();
    }
    m_inspectorDock->setWidget(widget);
    if (widget) {
        m_inspectorDock->show();
        resizeDocks({m_inspectorDock}, {kInspectorWidth}, Qt::Horizontal);
    } else {
        m_inspectorDock->hide();
    }
}

void MainWindow::setInspectorVisible(bool visible) {
    m_inspectorDock->setVisible(visible);
    if (visible) {
        resizeDocks({m_inspectorDock}, {kInspectorWidth}, Qt::Horizontal);
    }
}

SessionsView* MainWindow::sessionsView() const {
    return m_sessionsView;
}

TopologyView* MainWindow::topologyView() const {
    return m_topologyView;
}

BeaconInspectorDrawer* MainWindow::beaconInspector() const {
    return m_beaconInspector;
}

void MainWindow::setTrayEnabledForTesting(bool enabled) {
    m_trayEnabledOverride = enabled;
}

void MainWindow::resetForServerSwitch() {
    while (m_workspaceTabs && m_workspaceTabs->count() > 0) {
        onWorkspaceTabCloseRequested(0);
    }
    m_workspaceTabWidgets.clear();
    if (m_workspaceDock) {
        m_workspaceDock->hide();
    }
    if (m_beaconInspector) {
        m_beaconInspector->clear();
    }
    setInspectorVisible(false);
    m_domainInitialized.fill(false);
    switchDomain(m_currentDomain);
    refreshStatusBar();
}

void MainWindow::quitApplication() {
    m_forceQuit = true;
    saveLayoutSettings();
    invokeShutdownOnce();
    close();
    QCoreApplication::quit();
}

void MainWindow::setShutdownCallback(std::function<void()> cb) {
    m_shutdownCallback = std::move(cb);
}

void MainWindow::openCommandPalette() {
    if (!m_commandPalette) {
        m_commandPalette = new CommandPalette(this);
        connect(m_commandPalette, &CommandPalette::entryActivated,
                this, &MainWindow::onPaletteEntryActivated);
    }

    QList<PaletteEntry> entries;
    for (const DomainMeta& meta : domainMetas()) {
        entries.append({
            QString::fromLatin1(meta.id),
            tr(meta.title),
            tr(meta.description),
            tr("工作域"),
        });
    }

    if (m_state) {
        for (const core::Beacon& b : m_state->beacons()) {
            const QString host = b.hostname.isEmpty() ? b.id : b.hostname;
            const QString sub = QStringLiteral("%1 @ %2 (%3/%4)")
                                    .arg(b.username.isEmpty() ? QStringLiteral("unknown") : b.username,
                                         b.internalIp.isEmpty() ? QStringLiteral("-") : b.internalIp,
                                         b.os.isEmpty() ? QStringLiteral("?") : b.os,
                                         b.arch.isEmpty() ? QStringLiteral("?") : b.arch);
            entries.append({
                QStringLiteral("beacon:") + b.id,
                host,
                sub,
                QStringLiteral("Beacon"),
            });
        }

        for (const core::Listener& l : m_state->listeners()) {
            const QString name = l.name.isEmpty() ? l.id : l.name;
            const QString sub = QStringLiteral("%1://%2:%3 (%4)")
                                    .arg(l.protocol,
                                         l.host,
                                         QString::number(l.port),
                                         l.status);
            entries.append({
                QStringLiteral("listener:") + l.id,
                name,
                sub,
                tr("监听器"),
            });
        }
    }

    entries.append({
        QStringLiteral("action:toggle-nav"),
        tr("展开 / 收起左侧导航栏"),
        tr("在 56px 图标模式与 184px 完整导航之间切换"),
        tr("操作"),
    });
    entries.append({
        QStringLiteral("action:toggle-inspector"),
        tr("显示 / 隐藏详情检查器"),
        tr("切换右侧 320px 详情抽屉"),
        tr("操作"),
    });
    entries.append({
        QStringLiteral("action:switch-server"),
        tr("切换服务器"),
        tr("重新打开连接对话框以切换 Teamserver"),
        tr("操作"),
    });

    m_commandPalette->setEntries(entries);
    m_commandPalette->openCentered();
}

void MainWindow::toggleNavExpanded() {
    m_navExpanded = !m_navExpanded;
    updateNavRailAppearance();
}

void MainWindow::closeEvent(QCloseEvent* event) {
    if (!m_forceQuit && isTrayActive()) {
        hide();
        event->ignore();
        return;
    }

    saveLayoutSettings();
    invokeShutdownOnce();
    event->accept();
    QCoreApplication::quit();
}

void MainWindow::onWorkspaceTabCloseRequested(int index) {
    QWidget* w = m_workspaceTabs->widget(index);
    if (w) {
        const QString key = w->property("workspaceKey").toString();
        if (!key.isEmpty()) {
            m_workspaceTabWidgets.remove(key);
        }
    }
    m_workspaceTabs->removeTab(index);
    if (w) {
        w->deleteLater();
    }
    if (m_workspaceTabs->count() == 0) {
        m_workspaceDock->hide();
    }
}

void MainWindow::onTrayActivated(QSystemTrayIcon::ActivationReason reason) {
    if (reason == QSystemTrayIcon::Trigger || reason == QSystemTrayIcon::DoubleClick) {
        showNormal();
        raise();
        activateWindow();
    }
}

void MainWindow::onNewBeaconArrived(const core::Beacon& beacon) {
    if (!m_trayIcon || !m_trayIcon->isVisible()) {
        return;
    }
    const QString host = beacon.hostname.isEmpty() ? beacon.id : beacon.hostname;
    const QString ip = beacon.internalIp.isEmpty() ? beacon.externalIp : beacon.internalIp;
    m_trayIcon->showMessage(
        tr("新 Beacon 上线"),
        tr("%1 (%2) · %3").arg(host, ip, beacon.username),
        QSystemTrayIcon::Information,
        4000);
}

void MainWindow::onPaletteEntryActivated(const QString& id) {
    for (const DomainMeta& meta : domainMetas()) {
        if (id == QLatin1String(meta.id)) {
            switchDomain(meta.domain);
            return;
        }
    }
    if (id.startsWith(QStringLiteral("beacon:"))) {
        const QString beaconId = id.mid(QStringLiteral("beacon:").size());
        switchDomain(WorkDomain::Sessions);
        if (m_sessionsView) {
            m_sessionsView->selectBeaconById(beaconId);
        }
        emit beaconSelected(beaconId);
        return;
    }
    if (id.startsWith(QStringLiteral("listener:"))) {
        switchDomain(WorkDomain::InfraPayloads);
        return;
    }
    if (id == QStringLiteral("action:toggle-nav")) {
        toggleNavExpanded();
    } else if (id == QStringLiteral("action:toggle-inspector")) {
        setInspectorVisible(m_inspectorDock->isHidden());
    } else if (id == QStringLiteral("action:switch-server")) {
        emit switchServerRequested();
    }
}

void MainWindow::refreshStatusBar() {
    QString urlText;
    bool wsConnected = false;
    int latencyMs = -1;
    int onlineBeacons = 0;
    int activeListeners = 0;

    if (m_state) {
        urlText = m_state->serverUrl();
        wsConnected = m_state->wsConnected();
        latencyMs = m_state->wsLatencyMs();

        for (const core::Beacon& b : m_state->beacons()) {
            if (b.status.compare(QStringLiteral("online"), Qt::CaseInsensitive) == 0) {
                ++onlineBeacons;
            }
        }
        for (const core::Listener& l : m_state->listeners()) {
            if (l.status.compare(QStringLiteral("stopped"), Qt::CaseInsensitive) != 0 &&
                l.status.compare(QStringLiteral("offline"), Qt::CaseInsensitive) != 0) {
                ++activeListeners;
            }
        }
    }

    if (urlText.isEmpty() && m_api) {
        urlText = m_api->baseUrl().toString();
    }

    const QUrl parsed(urlText);
    const bool isTls = parsed.scheme().compare(QStringLiteral("https"), Qt::CaseInsensitive) == 0;
    m_tlsIconLabel->setPixmap(
        theme::svgIcon(QStringLiteral("lock"),
                       isTls ? theme::Tokens::pillOnlineFg : theme::Tokens::textMuted,
                       14)
            .pixmap(14, 14));
    m_tlsIconLabel->setToolTip(isTls ? tr("TLS 已加密") : tr("非 TLS 连接"));

    m_serverUrlLabel->setText(urlText.isEmpty() ? tr("未连接") : urlText);

    const QColor dotColor = wsConnected ? theme::Tokens::pillOnlineFg : theme::Tokens::pillOfflineFg;
    m_wsDotLabel->setStyleSheet(QStringLiteral("background-color: %1; border-radius: 4px;").arg(dotColor.name()));

    if (wsConnected) {
        m_wsStatusLabel->setText(latencyMs >= 0
                                     ? tr("WS 在线 · %1 ms").arg(latencyMs)
                                     : tr("WS 在线"));
    } else {
        m_wsStatusLabel->setText(tr("WS 离线"));
    }

    m_beaconCountLabel->setText(tr("在线 Beacon: %1").arg(onlineBeacons));
    m_listenerCountLabel->setText(tr("监听: %1").arg(activeListeners));
}

void MainWindow::updateNavRailAppearance() {
    m_navRail->setFixedWidth(m_navExpanded ? kNavExpandedWidth : kNavCollapsedWidth);

    if (auto* brandText = m_navRail->findChild<QWidget*>(QStringLiteral("navBrandText"))) {
        brandText->setVisible(m_navExpanded);
    }
    if (auto* sectionLabel = m_navRail->findChild<QLabel*>(QStringLiteral("navSectionLabel"))) {
        sectionLabel->setVisible(m_navExpanded);
    }

    const Qt::ToolButtonStyle style =
        m_navExpanded ? Qt::ToolButtonTextBesideIcon : Qt::ToolButtonIconOnly;

    const auto& metas = domainMetas();
    for (size_t i = 0; i < metas.size(); ++i) {
        QToolButton* btn = m_navButtons[i];
        if (!btn) {
            continue;
        }
        const bool active = (m_currentDomain == metas[i].domain);
        const QColor iconColor = active ? theme::Tokens::accent : theme::Tokens::textSecondary;
        btn->setIcon(theme::svgIcon(QString::fromLatin1(metas[i].iconName), iconColor, 20));
        btn->setToolButtonStyle(style);
    }

    if (m_paletteButton) {
        m_paletteButton->setToolButtonStyle(style);
        m_paletteButton->setIcon(theme::svgIcon(QStringLiteral("search"), theme::Tokens::textSecondary, 18));
    }
    if (m_navToggleButton) {
        m_navToggleButton->setToolButtonStyle(style);
        m_navToggleButton->setText(m_navExpanded ? tr("收起导航") : tr("展开导航"));
        m_navToggleButton->setIcon(theme::svgIcon(
            m_navExpanded ? QStringLiteral("panel-collapse") : QStringLiteral("panel-expand"),
            theme::Tokens::textSecondary, 18));
    }
}

bool MainWindow::isTrayActive() const {
    if (m_trayEnabledOverride.has_value()) {
        return *m_trayEnabledOverride;
    }
    return m_trayIcon && QSystemTrayIcon::isSystemTrayAvailable() && m_trayIcon->isVisible();
}

void MainWindow::saveLayoutSettings() {
    QSettings settings(QString::fromLatin1(kSettingsOrg), QString::fromLatin1(kSettingsApp));
    settings.setValue(QStringLiteral("MainWindow/geometry"), saveGeometry());
    settings.setValue(QStringLiteral("MainWindow/state"), saveState());
    settings.setValue(QStringLiteral("MainWindow/navExpanded"), m_navExpanded);
    settings.setValue(QStringLiteral("MainWindow/currentDomain"), static_cast<int>(m_currentDomain));
}

void MainWindow::restoreLayoutSettings() {
    QSettings settings(QString::fromLatin1(kSettingsOrg), QString::fromLatin1(kSettingsApp));
    const QByteArray geom = settings.value(QStringLiteral("MainWindow/geometry")).toByteArray();
    if (!geom.isEmpty()) {
        restoreGeometry(geom);
    } else {
        resize(1360, 860);
    }

    const QByteArray stateBytes = settings.value(QStringLiteral("MainWindow/state")).toByteArray();
    if (!stateBytes.isEmpty()) {
        restoreState(stateBytes);
    }

    if (m_workspaceTabs && m_workspaceTabs->count() == 0) {
        m_workspaceDock->hide();
    }
    if (m_inspectorDock && (!m_inspectorDock->widget() || (m_beaconInspector && !m_beaconInspector->hasBeacon()))) {
        m_inspectorDock->hide();
    }

    m_navExpanded = settings.value(QStringLiteral("MainWindow/navExpanded"), false).toBool();
    const int savedDomain = settings.value(QStringLiteral("MainWindow/currentDomain"), 0).toInt();
    if (savedDomain >= 0 && savedDomain < static_cast<int>(domainMetas().size())) {
        m_currentDomain = static_cast<WorkDomain>(savedDomain);
    }
    updateNavRailAppearance();
}

void MainWindow::invokeShutdownOnce() {
    if (m_shutdownInvoked) {
        return;
    }
    m_shutdownInvoked = true;
    if (m_shutdownCallback) {
        m_shutdownCallback();
    }
    if (m_launcher) {
        m_launcher->stopGracefully();
    }
}

void MainWindow::openBeaconWorkspace(const QString& kind, const core::Beacon& beacon) {
    emit workspaceOpenRequested(kind, beacon);

    const QString key = QStringLiteral("%1:%2").arg(kind, beacon.id);
    const QString host = beacon.hostname.isEmpty() ? beacon.id : beacon.hostname;
    QString kindTitle = kind;
    if (kind == QLatin1String("terminal")) {
        kindTitle = tr("终端");
    } else if (kind == QLatin1String("files")) {
        kindTitle = tr("文件");
    } else if (kind == QLatin1String("process")) {
        kindTitle = tr("进程");
    } else if (kind == QLatin1String("screen")) {
        kindTitle = tr("屏幕");
    } else if (kind == QLatin1String("manage")) {
        kindTitle = tr("管理");
    }

    if (hasWorkspaceTab(key)) {
        openWorkspaceTab(key, QStringLiteral("%1 · %2").arg(host, kindTitle), nullptr);
        return;
    }

    if (kind == QLatin1String("terminal")) {
        auto* terminal = new TerminalWorkspace(beacon, m_state, m_api, m_workspaceTabs);
        openWorkspaceTab(key, QStringLiteral("%1 · %2").arg(host, kindTitle), terminal);
        return;
    }

    if (kind == QLatin1String("files")) {
        auto* files = new FileBrowserWorkspace(beacon, m_state, m_api, m_workspaceTabs);
        openWorkspaceTab(key, QStringLiteral("%1 · %2").arg(host, kindTitle), files);
        return;
    }

    if (kind == QLatin1String("process")) {
        auto* proc = new ProcessTreeWorkspace(beacon, m_state, m_api, m_workspaceTabs);
        openWorkspaceTab(key, QStringLiteral("%1 · %2").arg(host, kindTitle), proc);
        return;
    }

    if (kind == QLatin1String("screen")) {
        auto* screen = new RemoteDesktopWorkspace(beacon, m_state, m_api, m_workspaceTabs);
        openWorkspaceTab(key, QStringLiteral("%1 · %2").arg(host, kindTitle), screen);
        return;
    }

    if (kind == QLatin1String("manage")) {
        auto* manage = new BeaconManageWorkspace(beacon, m_state, m_api, m_workspaceTabs);
        openWorkspaceTab(key, QStringLiteral("%1 · %2").arg(host, kindTitle), manage);
        return;
    }

    auto* placeholder = new QLabel(
        tr("%1 (%2) · %3 工作区将在后续任务中挂载。").arg(host, beacon.id, kindTitle));
    placeholder->setAlignment(Qt::AlignCenter);
    placeholder->setProperty("role", QStringLiteral("muted"));
    openWorkspaceTab(key, QStringLiteral("%1 · %2").arg(host, kindTitle), placeholder);
}

QWidget* MainWindow::createDomainPlaceholder(WorkDomain domain) const {
    const DomainMeta& meta = metaForDomain(domain);
    auto* page = new QWidget();
    page->setProperty("surface", QStringLiteral("canvas"));

    auto* layout = new QVBoxLayout(page);
    layout->setContentsMargins(32, 32, 32, 32);
    layout->setAlignment(Qt::AlignCenter);

    auto* card = new QFrame(page);
    card->setProperty("panel", QStringLiteral("surface"));
    card->setFixedWidth(420);

    auto* cardLayout = new QVBoxLayout(card);
    cardLayout->setContentsMargins(28, 28, 28, 28);
    cardLayout->setSpacing(10);
    cardLayout->setAlignment(Qt::AlignCenter);

    auto* iconLabel = new QLabel(card);
    iconLabel->setPixmap(theme::svgIcon(QString::fromLatin1(meta.iconName), theme::Tokens::accent, 36).pixmap(36, 36));
    iconLabel->setAlignment(Qt::AlignCenter);
    cardLayout->addWidget(iconLabel);

    auto* titleLabel = new QLabel(tr(meta.title), card);
    QFont titleFont = theme::Tokens::uiFont(13.0);
    titleFont.setWeight(QFont::DemiBold);
    titleLabel->setFont(titleFont);
    titleLabel->setAlignment(Qt::AlignCenter);
    cardLayout->addWidget(titleLabel);

    auto* descLabel = new QLabel(tr(meta.description), card);
    descLabel->setProperty("role", QStringLiteral("muted"));
    descLabel->setWordWrap(true);
    descLabel->setAlignment(Qt::AlignCenter);
    cardLayout->addWidget(descLabel);

    layout->addWidget(card);
    return page;
}

} // namespace sovereign::ui
