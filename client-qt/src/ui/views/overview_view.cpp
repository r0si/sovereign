#include "ui/views/overview_view.h"

#include "core/app_state.h"
#include "models/beacon_table_model.h"
#include "models/event_list_model.h"
#include "net/transport_iface.h"
#include "ui/theme/pill_delegate.h"
#include "ui/theme/svg_icon_provider.h"
#include "ui/theme/theme_tokens.h"

#include <QAbstractItemView>
#include <QFrame>
#include <QHBoxLayout>
#include <QHeaderView>
#include <QJsonDocument>
#include <QJsonObject>
#include <QJsonParseError>
#include <QLabel>
#include <QPointer>
#include <QPushButton>
#include <QSplitter>
#include <QTableView>
#include <QTimer>
#include <QToolButton>
#include <QVBoxLayout>

namespace sovereign::ui {
namespace {

QFrame* buildKpiCard(const QString& objectName,
                     const QString& title,
                     const QString& caption,
                     const QString& iconName,
                     const QColor& accentColor,
                     const QColor& tintColor,
                     QLabel** outValueLabel,
                     QWidget* parent) {
    auto* card = new QFrame(parent);
    card->setObjectName(objectName);
    card->setProperty("kpi", true);
    card->setStyleSheet(QStringLiteral(
        "QFrame#%1 { background-color: #FFFFFF; border: 1px solid #E5E7EB;"
        " border-left: 3px solid %2; border-radius: 8px; }"
        "QFrame#%1:hover { border-color: #BFDBFE; border-left-color: %2; }")
        .arg(objectName, accentColor.name()));

    auto* layout = new QVBoxLayout(card);
    layout->setContentsMargins(16, 14, 16, 14);
    layout->setSpacing(6);

    auto* headerRow = new QHBoxLayout();
    headerRow->setSpacing(8);
    auto* titleLbl = new QLabel(title, card);
    titleLbl->setProperty("role", QStringLiteral("kpiTitle"));
    headerRow->addWidget(titleLbl, 1);

    auto* iconTile = new QLabel(card);
    iconTile->setFixedSize(34, 34);
    iconTile->setAlignment(Qt::AlignCenter);
    iconTile->setStyleSheet(QStringLiteral(
        "background-color: %1; border: none; border-radius: 8px;").arg(tintColor.name()));
    iconTile->setPixmap(theme::svgIcon(iconName, accentColor, 18).pixmap(18, 18));
    headerRow->addWidget(iconTile, 0, Qt::AlignTop);
    layout->addLayout(headerRow);

    auto* valueLbl = new QLabel(QStringLiteral("0"), card);
    valueLbl->setProperty("role", QStringLiteral("kpiValue"));
    QFont numFont = theme::Tokens::uiFont(23.0);
    numFont.setWeight(QFont::Bold);
    valueLbl->setFont(numFont);
    layout->addWidget(valueLbl);

    auto* captionLbl = new QLabel(caption, card);
    captionLbl->setProperty("role", QStringLiteral("kpiCaption"));
    layout->addWidget(captionLbl);

    if (outValueLabel) {
        *outValueLabel = valueLbl;
    }
    return card;
}

QJsonObject unwrapDataObject(const QJsonObject& root) {
    const QJsonValue data = root.value(QStringLiteral("data"));
    if (data.isObject()) {
        return data.toObject();
    }
    return root;
}

} // namespace

OverviewView::OverviewView(core::AppState* state,
                           net::TransportIface* api,
                           QWidget* parent)
    : QWidget(parent),
      m_state(state),
      m_api(api) {
    setProperty("surface", QStringLiteral("canvas"));

    m_beaconModel = new models::BeaconTableModel(this);
    m_beaconProxy = new models::BeaconFilterProxyModel(this);
    m_beaconProxy->setSourceModel(m_beaconModel);
    m_eventModel = new models::EventListModel(this);

    m_dashboardDebounceTimer = new QTimer(this);
    m_dashboardDebounceTimer->setSingleShot(true);
    m_dashboardDebounceTimer->setInterval(1500);
    connect(m_dashboardDebounceTimer, &QTimer::timeout, this, &OverviewView::refreshDashboard);

    setupUi();

    if (m_state) {
        connect(m_state, &core::AppState::beaconsReset, this, &OverviewView::syncFromAppState);
        connect(m_state, &core::AppState::beaconUpserted, this, &OverviewView::syncFromAppState);
        connect(m_state, &core::AppState::beaconRemoved, this, &OverviewView::syncFromAppState);
        connect(m_state, &core::AppState::listenersChanged, this, &OverviewView::syncFromAppState);
        connect(m_state, &core::AppState::eventsReset, this, [this]() {
            if (m_eventModel) {
                m_eventModel->setEvents(m_state->events());
            }
        });
        connect(m_state, &core::AppState::eventAppended, this, &OverviewView::onEventAppended);
        connect(m_state, &core::AppState::taskUpdated, this, &OverviewView::onTaskUpdated);
        syncFromAppState();
        m_eventModel->setEvents(m_state->events());
    }
}

void OverviewView::setupUi() {
    auto* root = new QVBoxLayout(this);
    root->setContentsMargins(16, 14, 16, 14);
    root->setSpacing(12);

    // Header row
    auto* headerRow = new QHBoxLayout();
    headerRow->setSpacing(12);
    auto* titleCol = new QVBoxLayout();
    titleCol->setSpacing(2);
    auto* heading = new QLabel(tr("全局态势总览"), this);
    heading->setProperty("role", QStringLiteral("pageTitle"));
    titleCol->addWidget(heading);
    auto* subtitle = new QLabel(tr("实时汇总在线会话、监听器与事件流"), this);
    subtitle->setProperty("role", QStringLiteral("pageSubtitle"));
    titleCol->addWidget(subtitle);
    headerRow->addLayout(titleCol);
    headerRow->addStretch(1);

    m_refreshBtn = new QPushButton(tr("刷新统计"), this);
    m_refreshBtn->setObjectName(QStringLiteral("overviewRefreshBtn"));
    m_refreshBtn->setIcon(theme::svgIcon(QStringLiteral("refresh"), theme::Tokens::textSecondary, 14));
    m_refreshBtn->setIconSize(QSize(14, 14));
    m_refreshBtn->setFixedHeight(30);
    connect(m_refreshBtn, &QPushButton::clicked, this, &OverviewView::refreshDashboard);
    headerRow->addWidget(m_refreshBtn, 0, Qt::AlignVCenter);
    root->addLayout(headerRow);

    // Dismissible error banner
    m_errorBanner = new QFrame(this);
    m_errorBanner->setObjectName(QStringLiteral("overviewErrorBanner"));
    m_errorBanner->setProperty("role", QStringLiteral("errorBanner"));
    auto* errLayout = new QHBoxLayout(m_errorBanner);
    errLayout->setContentsMargins(12, 8, 10, 8);
    errLayout->setSpacing(8);
    m_errorLabel = new QLabel(m_errorBanner);
    m_errorLabel->setObjectName(QStringLiteral("overviewErrorLabel"));
    m_errorLabel->setProperty("role", QStringLiteral("error"));
    m_errorLabel->setWordWrap(true);
    errLayout->addWidget(m_errorLabel, 1);
    auto* closeErrBtn = new QToolButton(m_errorBanner);
    closeErrBtn->setText(tr("关闭"));
    closeErrBtn->setProperty("role", QStringLiteral("errorLink"));
    connect(closeErrBtn, &QToolButton::clicked, this, &OverviewView::clearErrorBanner);
    errLayout->addWidget(closeErrBtn);
    m_errorBanner->hide();
    root->addWidget(m_errorBanner);

    // 4 KPI Cards
    auto* kpiRow = new QHBoxLayout();
    kpiRow->setSpacing(12);
    kpiRow->addWidget(buildKpiCard(QStringLiteral("kpiOnlineBeacons"), tr("在线 Beacon"),
                                   tr("当前在线会话"), QStringLiteral("sessions"),
                                   theme::Tokens::pillOnlineFg, theme::Tokens::pillOnlineBg,
                                   &m_onlineBeaconsValue, this), 1);
    kpiRow->addWidget(buildKpiCard(QStringLiteral("kpiActiveListeners"), tr("活跃 Listener"),
                                   tr("运行中的监听器"), QStringLiteral("infra"),
                                   theme::Tokens::accent, theme::Tokens::accentSelectedBg,
                                   &m_activeListenersValue, this), 1);
    kpiRow->addWidget(buildKpiCard(QStringLiteral("kpiPendingTasks"), tr("待执行任务"),
                                   tr("等待下发的指令"), QStringLiteral("terminal"),
                                   theme::Tokens::pillSleepFg, theme::Tokens::pillSleepBg,
                                   &m_pendingTasksValue, this), 1);
    kpiRow->addWidget(buildKpiCard(QStringLiteral("kpiTodayEvents"), tr("今日事件"),
                                   tr("已记录的事件"), QStringLiteral("events"),
                                   theme::Tokens::pillElevatedFg, theme::Tokens::pillElevatedBg,
                                   &m_todayEventsValue, this), 1);
    root->addLayout(kpiRow);

    // Bottom split: Recent active beacons & Live event feed
    auto* splitter = new QSplitter(Qt::Horizontal, this);

    auto* beaconsPanel = new QFrame(splitter);
    beaconsPanel->setObjectName(QStringLiteral("overviewBeaconsPanel"));
    beaconsPanel->setProperty("panel", QStringLiteral("surface"));
    auto* beaconsLayout = new QVBoxLayout(beaconsPanel);
    beaconsLayout->setContentsMargins(14, 12, 14, 12);
    beaconsLayout->setSpacing(8);
    auto* beaconsTitle = new QLabel(tr("最近活跃 Beacon（双击打开终端）"), beaconsPanel);
    beaconsTitle->setProperty("role", QStringLiteral("sectionTitle"));
    beaconsLayout->addWidget(beaconsTitle);

    m_beaconsTable = new QTableView(beaconsPanel);
    m_beaconsTable->setProperty("embedded", true);
    m_beaconsTable->setModel(m_beaconProxy);
    m_beaconsTable->setSelectionBehavior(QAbstractItemView::SelectRows);
    m_beaconsTable->setSelectionMode(QAbstractItemView::SingleSelection);
    m_beaconsTable->setEditTriggers(QAbstractItemView::NoEditTriggers);
    m_beaconsTable->setAlternatingRowColors(true);
    m_beaconsTable->setShowGrid(false);
    m_beaconsTable->verticalHeader()->setVisible(false);
    m_beaconsTable->verticalHeader()->setDefaultSectionSize(32);
    m_beaconsTable->horizontalHeader()->setStretchLastSection(true);
    m_beaconsTable->setItemDelegateForColumn(models::BeaconTableModel::ColStatus, new theme::PillDelegate(m_beaconsTable));
    m_beaconsTable->setItemDelegateForColumn(models::BeaconTableModel::ColUser, new theme::PillDelegate(m_beaconsTable));
    connect(m_beaconsTable, &QTableView::doubleClicked, this, &OverviewView::onBeaconDoubleClicked);
    beaconsLayout->addWidget(m_beaconsTable, 1);

    auto* eventsPanel = new QFrame(splitter);
    eventsPanel->setObjectName(QStringLiteral("overviewEventsPanel"));
    eventsPanel->setProperty("panel", QStringLiteral("surface"));
    auto* eventsLayout = new QVBoxLayout(eventsPanel);
    eventsLayout->setContentsMargins(14, 12, 14, 12);
    eventsLayout->setSpacing(8);
    auto* eventsTitle = new QLabel(tr("实时事件流"), eventsPanel);
    eventsTitle->setProperty("role", QStringLiteral("sectionTitle"));
    eventsLayout->addWidget(eventsTitle);

    m_eventsTable = new QTableView(eventsPanel);
    m_eventsTable->setProperty("embedded", true);
    m_eventsTable->setModel(m_eventModel);
    m_eventsTable->setSelectionBehavior(QAbstractItemView::SelectRows);
    m_eventsTable->setEditTriggers(QAbstractItemView::NoEditTriggers);
    m_eventsTable->setAlternatingRowColors(true);
    m_eventsTable->setShowGrid(false);
    m_eventsTable->verticalHeader()->setVisible(false);
    m_eventsTable->verticalHeader()->setDefaultSectionSize(28);
    m_eventsTable->horizontalHeader()->setStretchLastSection(true);
    m_eventsTable->setItemDelegateForColumn(models::EventListModel::ColLevel, new theme::PillDelegate(m_eventsTable));
    eventsLayout->addWidget(m_eventsTable, 1);

    splitter->addWidget(beaconsPanel);
    splitter->addWidget(eventsPanel);
    splitter->setStretchFactor(0, 3);
    splitter->setStretchFactor(1, 2);
    root->addWidget(splitter, 1);
}

void OverviewView::syncFromAppState() {
    if (!m_state) return;

    int online = 0;
    for (const core::Beacon& b : m_state->beacons()) {
        if (b.status.compare(QStringLiteral("online"), Qt::CaseInsensitive) == 0) {
            ++online;
        }
    }
    m_onlineBeaconsCount = online;

    int activeListeners = 0;
    for (const core::Listener& l : m_state->listeners()) {
        if (l.status.compare(QStringLiteral("stopped"), Qt::CaseInsensitive) != 0 &&
            l.status.compare(QStringLiteral("offline"), Qt::CaseInsensitive) != 0) {
            ++activeListeners;
        }
    }
    m_activeListenersCount = activeListeners;
    m_eventCount = static_cast<int>(m_state->events().size());

    m_beaconModel->setBeacons(m_state->beacons());
    updateKpiLabels();
}

void OverviewView::onEventAppended(const core::EventItem& event) {
    m_eventModel->appendEvent(event);
    if (m_state) {
        m_eventCount = static_cast<int>(m_state->events().size());
    } else {
        ++m_eventCount;
    }
    updateKpiLabels();
}

void OverviewView::onTaskUpdated(const core::Task& task) {
    Q_UNUSED(task);
    if (m_dashboardDebounceTimer && !m_dashboardDebounceTimer->isActive()) {
        m_dashboardDebounceTimer->start();
    }
}

void OverviewView::onBeaconDoubleClicked(const QModelIndex& proxyIndex) {
    if (!proxyIndex.isValid()) return;
    const QModelIndex srcIdx = m_beaconProxy->mapToSource(proxyIndex);
    const core::Beacon* b = m_beaconModel->beaconAt(srcIdx.row());
    if (b) {
        emit beaconActivated(*b);
        emit openTerminalRequested(*b);
    }
}

void OverviewView::refreshDashboard() {
    if (!m_api) return;
    QPointer<OverviewView> self(this);
    m_api->get(QStringLiteral("/api/v1/dashboard"),
               [self](const QByteArray& body, int status, const QString& err) {
                   if (!self) return;
                   if (status < 200 || status >= 300 || !err.isEmpty()) {
                       const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                       self->showErrorBanner(tr("刷新总览统计失败：%1").arg(detail));
                       return;
                   }
                   QJsonParseError pe{};
                   const QJsonDocument doc = QJsonDocument::fromJson(body, &pe);
                   if (pe.error != QJsonParseError::NoError || !doc.isObject()) {
                       self->showErrorBanner(tr("解析总览统计响应失败"));
                       return;
                   }
                   self->clearErrorBanner();
                   const QJsonObject obj = unwrapDataObject(doc.object());
                   if (obj.contains(QStringLiteral("pending_tasks"))) {
                       self->m_pendingTasksCount = obj.value(QStringLiteral("pending_tasks")).toInt();
                   } else if (obj.contains(QStringLiteral("pending_count"))) {
                       self->m_pendingTasksCount = obj.value(QStringLiteral("pending_count")).toInt();
                   }
                   self->updateKpiLabels();
               });
}

void OverviewView::updateKpiLabels() {
    if (m_onlineBeaconsValue) m_onlineBeaconsValue->setText(QString::number(m_onlineBeaconsCount));
    if (m_activeListenersValue) m_activeListenersValue->setText(QString::number(m_activeListenersCount));
    if (m_pendingTasksValue) m_pendingTasksValue->setText(QString::number(m_pendingTasksCount));
    if (m_todayEventsValue) m_todayEventsValue->setText(QString::number(m_eventCount));
}

void OverviewView::showErrorBanner(const QString& message) {
    if (!m_errorBanner || !m_errorLabel) return;
    m_errorLabel->setText(message);
    m_errorBanner->show();
}

void OverviewView::clearErrorBanner() {
    if (!m_errorBanner) return;
    m_errorBanner->hide();
    if (m_errorLabel) m_errorLabel->clear();
}

} // namespace sovereign::ui
