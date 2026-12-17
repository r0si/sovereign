#include "ui/views/events_audit_view.h"

#include "core/app_state.h"
#include "models/event_list_model.h"
#include "models/task_table_model.h"
#include "net/transport_iface.h"
#include "ui/theme/pill_delegate.h"
#include "ui/theme/theme_tokens.h"

#include <QAbstractItemView>
#include <QButtonGroup>
#include <QComboBox>
#include <QFrame>
#include <QHBoxLayout>
#include <QHeaderView>
#include <QItemSelectionModel>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QJsonParseError>
#include <QLabel>
#include <QLineEdit>
#include <QPlainTextEdit>
#include <QPointer>
#include <QPushButton>
#include <QSplitter>
#include <QStandardItem>
#include <QStandardItemModel>
#include <QTabWidget>
#include <QTableView>
#include <QToolButton>
#include <QVBoxLayout>

namespace sovereign::ui {
namespace {

constexpr int kPillKindRole = Qt::UserRole + 1;

QToolButton* makeSeverityChip(const QString& text, const QString& objectName, QWidget* parent) {
    auto* btn = new QToolButton(parent);
    btn->setObjectName(objectName);
    btn->setText(text);
    btn->setCheckable(true);
    btn->setFixedHeight(28);
    btn->setStyleSheet(QStringLiteral(
        "QToolButton { border: 1px solid #D1D5DB; border-radius: 4px; padding: 3px 10px; "
        "background: #FFFFFF; color: #4B5563; font-weight: 500; }"
        "QToolButton:hover { background: #F7F8FA; color: #111827; }"
        "QToolButton:checked { background: #EFF6FF; border-color: #2563EB; color: #2563EB; font-weight: 600; }"));
    return btn;
}

QJsonObject unwrapObj(const QByteArray& body, bool* ok = nullptr) {
    QJsonParseError pe{};
    const QJsonDocument doc = QJsonDocument::fromJson(body, &pe);
    if (pe.error != QJsonParseError::NoError || !doc.isObject()) {
        if (ok) *ok = false;
        return {};
    }
    if (ok) *ok = true;
    const QJsonObject root = doc.object();
    const QJsonValue data = root.value(QStringLiteral("data"));
    return data.isObject() ? data.toObject() : root;
}

QString jsonId(const QJsonValue& val) {
    if (val.isString()) return val.toString();
    if (val.isDouble()) return QString::number(val.toInteger());
    return {};
}

} // namespace

EventsAuditView::EventsAuditView(core::AppState* state,
                                 net::TransportIface* api,
                                 QWidget* parent)
    : QWidget(parent),
      m_state(state),
      m_api(api) {
    setProperty("surface", QStringLiteral("canvas"));

    m_taskModel = new models::TaskTableModel(this);
    m_taskProxy = new models::TaskFilterProxyModel(this);
    m_taskProxy->setSourceModel(m_taskModel);

    m_eventModel = new models::EventListModel(this);
    m_eventProxy = new models::EventFilterProxyModel(this);
    m_eventProxy->setSourceModel(m_eventModel);

    setupUi();

    if (m_state) {
        connect(m_state, &core::AppState::taskUpdated, this, &EventsAuditView::onTaskUpdated);
        connect(m_state, &core::AppState::eventsReset, this, [this]() {
            if (m_eventModel) {
                m_eventModel->setEvents(m_state->events());
            }
        });
        connect(m_state, &core::AppState::eventAppended, this, &EventsAuditView::onEventAppended);
        m_eventModel->setEvents(m_state->events());
    }
}

void EventsAuditView::setupUi() {
    auto* root = new QVBoxLayout(this);
    root->setContentsMargins(16, 14, 16, 14);
    root->setSpacing(10);

    m_errorBanner = new QFrame(this);
    m_errorBanner->setObjectName(QStringLiteral("eventsErrorBanner"));
    m_errorBanner->setStyleSheet(QStringLiteral(
        "#eventsErrorBanner { background-color: #FEF2F2; border: 1px solid #FECACA; border-radius: 6px; }"));
    auto* errLayout = new QHBoxLayout(m_errorBanner);
    errLayout->setContentsMargins(10, 6, 10, 6);
    m_errorLabel = new QLabel(m_errorBanner);
    m_errorLabel->setObjectName(QStringLiteral("eventsErrorLabel"));
    m_errorLabel->setStyleSheet(QStringLiteral("color: #B91C1C; font-weight: 500;"));
    m_errorLabel->setWordWrap(true);
    errLayout->addWidget(m_errorLabel, 1);
    auto* errClose = new QToolButton(m_errorBanner);
    errClose->setText(tr("关闭"));
    errClose->setStyleSheet(QStringLiteral("color: #B91C1C;"));
    connect(errClose, &QToolButton::clicked, this, &EventsAuditView::clearErrorBanner);
    errLayout->addWidget(errClose);
    m_errorBanner->hide();
    root->addWidget(m_errorBanner);

    m_tabs = new QTabWidget(this);
    m_tabs->setObjectName(QStringLiteral("eventsAuditTabs"));
    m_tabs->addTab(createTasksTab(), tr("全局任务 (Tasks)"));
    m_tabs->addTab(createEventsTab(), tr("实时事件流 (Events)"));
    m_tabs->addTab(createAuditTab(), tr("审计链校验 (Audit Chain)"));
    root->addWidget(m_tabs, 1);
}

QWidget* EventsAuditView::createTasksTab() {
    auto* page = new QWidget(this);
    auto* layout = new QVBoxLayout(page);
    layout->setContentsMargins(12, 12, 12, 12);
    layout->setSpacing(10);

    auto* bar = new QHBoxLayout();
    m_taskSearchEdit = new QLineEdit(page);
    m_taskSearchEdit->setPlaceholderText(tr("搜索任务 ID、Beacon、类型、命令或输出..."));
    m_taskSearchEdit->setClearButtonEnabled(true);
    connect(m_taskSearchEdit, &QLineEdit::textChanged, m_taskProxy, &models::TaskFilterProxyModel::setSearchText);
    bar->addWidget(m_taskSearchEdit, 1);

    m_taskStatusCombo = new QComboBox(page);
    m_taskStatusCombo->addItem(tr("全部状态"), QString());
    m_taskStatusCombo->addItem(tr("等待中"), QStringLiteral("pending"));
    m_taskStatusCombo->addItem(tr("执行中"), QStringLiteral("running"));
    m_taskStatusCombo->addItem(tr("已完成"), QStringLiteral("completed"));
    m_taskStatusCombo->addItem(tr("失败"), QStringLiteral("failed"));
    connect(m_taskStatusCombo, &QComboBox::currentIndexChanged, this, [this]() {
        m_taskProxy->setStatusFilter(m_taskStatusCombo->currentData().toString());
    });
    bar->addWidget(m_taskStatusCombo);

    auto* refreshBtn = new QPushButton(tr("刷新任务"), page);
    connect(refreshBtn, &QPushButton::clicked, this, &EventsAuditView::refreshTasks);
    bar->addWidget(refreshBtn);
    layout->addLayout(bar);

    auto* splitter = new QSplitter(Qt::Vertical, page);
    m_tasksTable = new QTableView(splitter);
    m_tasksTable->setModel(m_taskProxy);
    m_tasksTable->setSelectionBehavior(QAbstractItemView::SelectRows);
    m_tasksTable->setSelectionMode(QAbstractItemView::SingleSelection);
    m_tasksTable->setEditTriggers(QAbstractItemView::NoEditTriggers);
    m_tasksTable->setAlternatingRowColors(true);
    m_tasksTable->setShowGrid(false);
    m_tasksTable->verticalHeader()->setVisible(false);
    m_tasksTable->verticalHeader()->setDefaultSectionSize(32);
    m_tasksTable->horizontalHeader()->setStretchLastSection(true);
    m_tasksTable->setItemDelegateForColumn(models::TaskTableModel::ColStatus, new theme::PillDelegate(m_tasksTable));
    connect(m_tasksTable->selectionModel(), &QItemSelectionModel::selectionChanged,
            this, &EventsAuditView::onTaskSelectionChanged);

    m_taskOutputEdit = new QPlainTextEdit(splitter);
    m_taskOutputEdit->setReadOnly(true);
    m_taskOutputEdit->setFont(theme::Tokens::monoFont(9.0));
    m_taskOutputEdit->setPlaceholderText(tr("选择一条任务以预览执行输出..."));

    splitter->addWidget(m_tasksTable);
    splitter->addWidget(m_taskOutputEdit);
    splitter->setStretchFactor(0, 2);
    splitter->setStretchFactor(1, 1);
    layout->addWidget(splitter, 1);

    return page;
}

QWidget* EventsAuditView::createEventsTab() {
    auto* page = new QWidget(this);
    auto* layout = new QVBoxLayout(page);
    layout->setContentsMargins(12, 12, 12, 12);
    layout->setSpacing(10);

    auto* bar = new QHBoxLayout();
    m_eventSearchEdit = new QLineEdit(page);
    m_eventSearchEdit->setPlaceholderText(tr("搜索事件消息、分类或 Beacon..."));
    m_eventSearchEdit->setClearButtonEnabled(true);
    connect(m_eventSearchEdit, &QLineEdit::textChanged, m_eventProxy, &models::EventFilterProxyModel::setSearchText);
    bar->addWidget(m_eventSearchEdit, 1);

    m_levelChipGroup = new QButtonGroup(this);
    m_levelChipGroup->setExclusive(true);

    struct LevelChip {
        const char* name;
        const char* label;
        const char* val;
    };
    const LevelChip chips[] = {
        {"eventLevelAll", QT_TR_NOOP("全部"), ""},
        {"eventLevelInfo", QT_TR_NOOP("信息"), "info"},
        {"eventLevelWarn", QT_TR_NOOP("警告"), "warn"},
        {"eventLevelError", QT_TR_NOOP("错误"), "error"},
    };
    for (int i = 0; i < 4; ++i) {
        auto* chip = makeSeverityChip(tr(chips[i].label), QString::fromLatin1(chips[i].name), page);
        if (i == 0) chip->setChecked(true);
        m_levelChipGroup->addButton(chip, i);
        bar->addWidget(chip);
        const QString val = QString::fromLatin1(chips[i].val);
        connect(chip, &QToolButton::clicked, this, [this, val]() {
            m_eventProxy->setLevelFilter(val);
        });
    }

    auto* clearBtn = new QPushButton(tr("清空视图"), page);
    connect(clearBtn, &QPushButton::clicked, m_eventModel, &models::EventListModel::clear);
    bar->addWidget(clearBtn);
    layout->addLayout(bar);

    m_eventsTable = new QTableView(page);
    m_eventsTable->setModel(m_eventProxy);
    m_eventsTable->setSelectionBehavior(QAbstractItemView::SelectRows);
    m_eventsTable->setEditTriggers(QAbstractItemView::NoEditTriggers);
    m_eventsTable->setAlternatingRowColors(true);
    m_eventsTable->setShowGrid(false);
    m_eventsTable->verticalHeader()->setVisible(false);
    m_eventsTable->verticalHeader()->setDefaultSectionSize(30);
    m_eventsTable->horizontalHeader()->setStretchLastSection(true);
    m_eventsTable->setItemDelegateForColumn(models::EventListModel::ColLevel, new theme::PillDelegate(m_eventsTable));
    layout->addWidget(m_eventsTable, 1);

    return page;
}

QWidget* EventsAuditView::createAuditTab() {
    auto* page = new QWidget(this);
    auto* layout = new QVBoxLayout(page);
    layout->setContentsMargins(12, 12, 12, 12);
    layout->setSpacing(10);

    auto* bar = new QHBoxLayout();
    auto* refreshBtn = new QPushButton(tr("刷新审计日志"), page);
    connect(refreshBtn, &QPushButton::clicked, this, &EventsAuditView::refreshAuditLogs);
    bar->addWidget(refreshBtn);

    auto* verifyBtn = new QPushButton(tr("校验审计链"), page);
    verifyBtn->setObjectName(QStringLiteral("auditVerifyBtn"));
    verifyBtn->setProperty("primary", true);
    connect(verifyBtn, &QPushButton::clicked, this, &EventsAuditView::verifyAuditChain);
    bar->addWidget(verifyBtn);

    bar->addSpacing(12);
    m_auditVerdictLabel = new QLabel(tr("尚未执行审计链校验"), page);
    m_auditVerdictLabel->setObjectName(QStringLiteral("auditVerdictLabel"));
    m_auditVerdictLabel->setProperty("role", QStringLiteral("secondary"));
    bar->addWidget(m_auditVerdictLabel, 1);
    layout->addLayout(bar);

    m_auditModel = new QStandardItemModel(0, 7, page);
    m_auditModel->setHorizontalHeaderLabels({
        tr("ID"), tr("时间"), tr("操作者"), tr("动作"), tr("目标"), tr("Entry Hash"), tr("签名/结果")
    });

    m_auditTable = new QTableView(page);
    m_auditTable->setModel(m_auditModel);
    m_auditTable->setSelectionBehavior(QAbstractItemView::SelectRows);
    m_auditTable->setEditTriggers(QAbstractItemView::NoEditTriggers);
    m_auditTable->setAlternatingRowColors(true);
    m_auditTable->setShowGrid(false);
    m_auditTable->verticalHeader()->setVisible(false);
    m_auditTable->verticalHeader()->setDefaultSectionSize(30);
    m_auditTable->horizontalHeader()->setStretchLastSection(true);
    m_auditTable->setItemDelegateForColumn(6, new theme::PillDelegate(m_auditTable));
    layout->addWidget(m_auditTable, 1);

    return page;
}

void EventsAuditView::refreshTasks() {
    if (!m_api) return;
    QPointer<EventsAuditView> self(this);
    m_api->get(QStringLiteral("/api/v1/tasks"),
               [self](const QByteArray& body, int status, const QString& err) {
                   if (!self) return;
                   if (status < 200 || status >= 300 || !err.isEmpty()) {
                       const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                       self->showErrorBanner(tr("加载任务列表失败：%1").arg(detail));
                       return;
                   }
                   QJsonParseError pe{};
                   const QJsonDocument doc = QJsonDocument::fromJson(body, &pe);
                   if (pe.error != QJsonParseError::NoError || !doc.isObject()) {
                       self->showErrorBanner(tr("解析任务列表响应失败"));
                       return;
                   }
                   self->clearErrorBanner();
                   const QJsonObject root = doc.object();
                   QJsonArray arr = root.value(QStringLiteral("data")).toArray();
                   if (arr.isEmpty()) arr = root.value(QStringLiteral("Tasks")).toArray();
                   if (arr.isEmpty()) arr = root.value(QStringLiteral("tasks")).toArray();
                   QList<core::Task> tasks;
                   tasks.reserve(arr.size());
                   for (const QJsonValue& v : arr) {
                       if (v.isObject()) {
                           tasks.append(core::Task::fromJson(v.toObject()));
                       }
                   }
                   self->m_taskModel->setTasks(tasks);
               });
}

void EventsAuditView::refreshAuditLogs() {
    if (!m_api) return;
    QPointer<EventsAuditView> self(this);
    m_api->get(QStringLiteral("/audit/logs?page=1&pageSize=100"),
               [self](const QByteArray& body, int status, const QString& err) {
                   if (!self) return;
                   if (status < 200 || status >= 300 || !err.isEmpty()) {
                       const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                       self->showErrorBanner(tr("加载审计日志失败：%1").arg(detail));
                       return;
                   }
                   bool ok = false;
                   const QJsonObject obj = unwrapObj(body, &ok);
                   if (!ok) {
                       self->showErrorBanner(tr("解析审计日志响应失败"));
                       return;
                   }
                   self->clearErrorBanner();
                   QJsonArray logs = obj.value(QStringLiteral("logs")).toArray();
                   if (logs.isEmpty()) logs = obj.value(QStringLiteral("data")).toArray();
                   self->m_auditModel->removeRows(0, self->m_auditModel->rowCount());
                   for (const QJsonValue& v : logs) {
                       if (!v.isObject()) continue;
                       const QJsonObject row = v.toObject();
                       const QString id = jsonId(row.value(QStringLiteral("id")));
                       const QString ts = row.value(QStringLiteral("created_at")).toString();
                       QString actor = row.value(QStringLiteral("user")).toString();
                       if (actor.isEmpty()) actor = row.value(QStringLiteral("actor")).toString();
                       const QString action = row.value(QStringLiteral("action")).toString();
                       QString target = row.value(QStringLiteral("resource")).toString();
                       if (target.isEmpty()) target = row.value(QStringLiteral("target")).toString();
                       QString hash = row.value(QStringLiteral("entry_hash")).toString();
                       if (hash.isEmpty()) hash = row.value(QStringLiteral("hash")).toString();
                       const QString sig = row.value(QStringLiteral("signature")).toString();
                       const bool success = row.value(QStringLiteral("success")).toBool(true);

                       auto* idItem = new QStandardItem(id);
                       idItem->setFont(theme::Tokens::monoFont(9.0));
                       auto* hashItem = new QStandardItem(hash.left(16));
                       hashItem->setToolTip(hash);
                       hashItem->setFont(theme::Tokens::monoFont(9.0));

                       const QString badgeText = !sig.isEmpty() ? tr("已签名") : (success ? tr("成功") : tr("失败"));
                       const theme::PillKind kind = !sig.isEmpty() ? theme::PillKind::Elevated
                                                  : (success ? theme::PillKind::Online : theme::PillKind::Offline);
                       auto* sigItem = new QStandardItem(badgeText);
                       sigItem->setData(QVariant::fromValue(kind), kPillKindRole);
                       sigItem->setTextAlignment(Qt::AlignCenter);

                       self->m_auditModel->appendRow({
                           idItem,
                           new QStandardItem(ts),
                           new QStandardItem(actor),
                           new QStandardItem(action),
                           new QStandardItem(target),
                           hashItem,
                           sigItem,
                       });
                   }
               });
}

void EventsAuditView::verifyAuditChain() {
    if (!m_api) return;
    QPointer<EventsAuditView> self(this);
    m_api->get(QStringLiteral("/audit/verify"),
               [self](const QByteArray& body, int status, const QString& err) {
                   if (!self) return;
                   if (status < 200 || status >= 300 || !err.isEmpty()) {
                       const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                       self->showErrorBanner(tr("校验审计链失败：%1").arg(detail));
                       return;
                   }
                   bool ok = false;
                   const QJsonObject obj = unwrapObj(body, &ok);
                   if (!ok) {
                       self->showErrorBanner(tr("解析审计链校验结果失败"));
                       return;
                   }
                   self->clearErrorBanner();
                   const bool chainOk = obj.value(QStringLiteral("ok")).toBool();
                   const int checked = obj.value(QStringLiteral("checked")).toInt();
                   const QString sigKind = obj.value(QStringLiteral("signature_kind")).toString();
                   if (chainOk) {
                       self->m_auditVerdictLabel->setText(
                           tr("审计链完整（已校验 %1 条 · %2）").arg(checked).arg(sigKind));
                       self->m_auditVerdictLabel->setStyleSheet(
                           QStringLiteral("color: #047857; font-weight: 600;"));
                   } else {
                       const int badId = obj.value(QStringLiteral("first_bad_id")).toInt();
                       const QString reason = obj.value(QStringLiteral("reason")).toString();
                       self->m_auditVerdictLabel->setText(
                           tr("审计链异常（行 #%1：%2）").arg(badId).arg(reason));
                       self->m_auditVerdictLabel->setStyleSheet(
                           QStringLiteral("color: #B91C1C; font-weight: 600;"));
                   }
               });
}

void EventsAuditView::onTaskUpdated(const core::Task& task) {
    m_taskModel->upsertTask(task);
}

void EventsAuditView::onEventAppended(const core::EventItem& event) {
    m_eventModel->appendEvent(event);
}

void EventsAuditView::onTaskSelectionChanged() {
    const auto rows = m_tasksTable->selectionModel()->selectedRows();
    if (rows.isEmpty()) {
        m_selectedTaskId.clear();
        m_taskOutputEdit->clear();
        return;
    }
    const QModelIndex srcIdx = m_taskProxy->mapToSource(rows.first());
    const core::Task* t = m_taskModel->taskAt(srcIdx.row());
    if (!t) {
        m_selectedTaskId.clear();
        m_taskOutputEdit->clear();
        return;
    }
    m_selectedTaskId = t->id;
    m_taskOutputEdit->setPlainText(t->output);

    if (t->output.isEmpty() && m_api && !t->id.isEmpty()) {
        const QString taskId = t->id;
        QPointer<EventsAuditView> self(this);
        m_api->get(QStringLiteral("/api/v1/tasks/%1").arg(taskId),
                   [self, taskId](const QByteArray& body, int status, const QString& err) {
                       if (!self) return;
                       if (status < 200 || status >= 300 || !err.isEmpty()) {
                           if (self->m_selectedTaskId == taskId) {
                               const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                               self->showErrorBanner(tr("获取任务详情失败：%1").arg(detail));
                           }
                           return;
                       }
                       bool ok = false;
                       const QJsonObject obj = unwrapObj(body, &ok);
                       if (!ok) return;
                       const core::Task full = core::Task::fromJson(obj);
                       if (!full.id.isEmpty()) {
                           self->m_taskModel->upsertTask(full);
                           if (self->m_selectedTaskId == taskId) {
                               self->m_taskOutputEdit->setPlainText(full.output);
                           }
                       }
                   });
    }
}

void EventsAuditView::showErrorBanner(const QString& message) {
    if (!m_errorBanner || !m_errorLabel) return;
    m_errorLabel->setText(message);
    m_errorBanner->show();
}

void EventsAuditView::clearErrorBanner() {
    if (!m_errorBanner) return;
    m_errorBanner->hide();
    if (m_errorLabel) m_errorLabel->clear();
}

} // namespace sovereign::ui
