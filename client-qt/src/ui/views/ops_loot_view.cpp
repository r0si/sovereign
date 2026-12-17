#include "ui/views/ops_loot_view.h"

#include "core/app_state.h"
#include "net/transport_iface.h"
#include "ui/theme/pill_delegate.h"
#include "ui/theme/theme_tokens.h"

#include <QAbstractItemView>
#include <QCheckBox>
#include <QComboBox>
#include <QDialog>
#include <QDialogButtonBox>
#include <QFormLayout>
#include <QFrame>
#include <QHBoxLayout>
#include <QHeaderView>
#include <QInputDialog>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QJsonParseError>
#include <QLabel>
#include <QLineEdit>
#include <QMessageBox>
#include <QPlainTextEdit>
#include <QPointer>
#include <QPushButton>
#include <QSplitter>
#include <QStandardItem>
#include <QStandardItemModel>
#include <QTabWidget>
#include <QTableView>
#include <QToolButton>
#include <QUrlQuery>
#include <QVBoxLayout>

namespace sovereign::ui {
namespace {

constexpr int kPillKindRole = Qt::UserRole + 1;
constexpr int kRecordIdRole = Qt::UserRole + 2;
constexpr int kSecretRawRole = Qt::UserRole + 3;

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

OpsLootView::OpsLootView(core::AppState* state,
                         net::TransportIface* api,
                         QWidget* parent)
    : QWidget(parent),
      m_state(state),
      m_api(api) {
    setProperty("surface", QStringLiteral("canvas"));
    setupUi();
}

void OpsLootView::setupUi() {
    auto* root = new QVBoxLayout(this);
    root->setContentsMargins(16, 14, 16, 14);
    root->setSpacing(10);

    m_errorBanner = new QFrame(this);
    m_errorBanner->setObjectName(QStringLiteral("opsErrorBanner"));
    m_errorBanner->setStyleSheet(QStringLiteral(
        "#opsErrorBanner { background-color: #FEF2F2; border: 1px solid #FECACA; border-radius: 6px; }"));
    auto* errLayout = new QHBoxLayout(m_errorBanner);
    errLayout->setContentsMargins(10, 6, 10, 6);
    m_errorLabel = new QLabel(m_errorBanner);
    m_errorLabel->setObjectName(QStringLiteral("opsErrorLabel"));
    m_errorLabel->setStyleSheet(QStringLiteral("color: #B91C1C; font-weight: 500;"));
    m_errorLabel->setWordWrap(true);
    errLayout->addWidget(m_errorLabel, 1);
    auto* errClose = new QToolButton(m_errorBanner);
    errClose->setText(tr("关闭"));
    errClose->setStyleSheet(QStringLiteral("color: #B91C1C;"));
    connect(errClose, &QToolButton::clicked, this, &OpsLootView::clearErrorBanner);
    errLayout->addWidget(errClose);
    m_errorBanner->hide();
    root->addWidget(m_errorBanner);

    m_tabs = new QTabWidget(this);
    m_tabs->setObjectName(QStringLiteral("opsTabs"));
    m_tabs->addTab(createCredentialsTab(), tr("凭据 (Credentials)"));
    m_tabs->addTab(createLootTab(), tr("战果与截屏 (Loot)"));
    m_tabs->addTab(createBofTab(), tr("BOF 模块"));
    m_tabs->addTab(createPivotingTab(), tr("代理与转发 (Pivoting)"));
    m_tabs->addTab(createOpsecTab(), tr("OPSEC 检查"));
    root->addWidget(m_tabs, 1);
}

QWidget* OpsLootView::createCredentialsTab() {
    auto* page = new QWidget(this);
    auto* layout = new QVBoxLayout(page);
    layout->setContentsMargins(12, 12, 12, 12);
    layout->setSpacing(10);

    auto* bar = new QHBoxLayout();
    auto* addBtn = new QPushButton(tr("新增凭据"), page);
    addBtn->setProperty("primary", true);
    connect(addBtn, &QPushButton::clicked, this, &OpsLootView::onAddCredentialClicked);
    bar->addWidget(addBtn);

    auto* confirmBtn = new QPushButton(tr("切换确认状态"), page);
    connect(confirmBtn, &QPushButton::clicked, this, &OpsLootView::onConfirmCredentialClicked);
    bar->addWidget(confirmBtn);

    auto* delBtn = new QPushButton(tr("删除"), page);
    connect(delBtn, &QPushButton::clicked, this, &OpsLootView::onDeleteCredentialClicked);
    bar->addWidget(delBtn);

    auto* showCheck = new QCheckBox(tr("显示明文/Hash"), page);
    connect(showCheck, &QCheckBox::toggled, this, &OpsLootView::onToggleSecretVisibility);
    bar->addWidget(showCheck);

    bar->addStretch(1);
    auto* refreshBtn = new QPushButton(tr("刷新"), page);
    connect(refreshBtn, &QPushButton::clicked, this, &OpsLootView::refreshCredentials);
    bar->addWidget(refreshBtn);
    layout->addLayout(bar);

    m_credsModel = new QStandardItemModel(0, 7, page);
    m_credsModel->setHorizontalHeaderLabels({
        tr("ID"), tr("域 / 主机"), tr("用户名"), tr("类型"), tr("凭据内容"), tr("来源"), tr("状态")
    });

    m_credsTable = new QTableView(page);
    m_credsTable->setModel(m_credsModel);
    m_credsTable->setSelectionBehavior(QAbstractItemView::SelectRows);
    m_credsTable->setSelectionMode(QAbstractItemView::SingleSelection);
    m_credsTable->setEditTriggers(QAbstractItemView::NoEditTriggers);
    m_credsTable->setAlternatingRowColors(true);
    m_credsTable->setShowGrid(false);
    m_credsTable->verticalHeader()->setVisible(false);
    m_credsTable->verticalHeader()->setDefaultSectionSize(32);
    m_credsTable->horizontalHeader()->setStretchLastSection(true);
    m_credsTable->setItemDelegateForColumn(6, new theme::PillDelegate(m_credsTable));
    layout->addWidget(m_credsTable, 1);
    return page;
}

QWidget* OpsLootView::createLootTab() {
    auto* page = new QWidget(this);
    auto* layout = new QVBoxLayout(page);
    layout->setContentsMargins(12, 12, 12, 12);
    layout->setSpacing(10);

    auto* bar = new QHBoxLayout();
    auto* delBtn = new QPushButton(tr("批量删除选中"), page);
    connect(delBtn, &QPushButton::clicked, this, &OpsLootView::onLootBulkDeleteClicked);
    bar->addWidget(delBtn);
    bar->addStretch(1);
    auto* refreshBtn = new QPushButton(tr("刷新战果"), page);
    connect(refreshBtn, &QPushButton::clicked, this, &OpsLootView::refreshLoot);
    bar->addWidget(refreshBtn);
    layout->addLayout(bar);

    m_lootModel = new QStandardItemModel(0, 5, page);
    m_lootModel->setHorizontalHeaderLabels({
        tr("类型"), tr("Beacon"), tr("名称 / 命令"), tr("大小 / 摘要"), tr("时间")
    });

    m_lootTable = new QTableView(page);
    m_lootTable->setModel(m_lootModel);
    m_lootTable->setSelectionBehavior(QAbstractItemView::SelectRows);
    m_lootTable->setSelectionMode(QAbstractItemView::ExtendedSelection);
    m_lootTable->setEditTriggers(QAbstractItemView::NoEditTriggers);
    m_lootTable->setAlternatingRowColors(true);
    m_lootTable->setShowGrid(false);
    m_lootTable->verticalHeader()->setVisible(false);
    m_lootTable->verticalHeader()->setDefaultSectionSize(32);
    m_lootTable->horizontalHeader()->setStretchLastSection(true);
    layout->addWidget(m_lootTable, 1);
    return page;
}

QWidget* OpsLootView::createBofTab() {
    auto* page = new QWidget(this);
    auto* layout = new QVBoxLayout(page);
    layout->setContentsMargins(12, 12, 12, 12);
    layout->setSpacing(10);

    auto* bar = new QHBoxLayout();
    auto* runBtn = new QPushButton(tr("在 Beacon 上执行"), page);
    runBtn->setProperty("primary", true);
    connect(runBtn, &QPushButton::clicked, this, &OpsLootView::onRunBofClicked);
    bar->addWidget(runBtn);

    auto* delBtn = new QPushButton(tr("删除 BOF"), page);
    connect(delBtn, &QPushButton::clicked, this, &OpsLootView::onDeleteBofClicked);
    bar->addWidget(delBtn);

    bar->addStretch(1);
    auto* refreshBtn = new QPushButton(tr("刷新 BOF"), page);
    connect(refreshBtn, &QPushButton::clicked, this, &OpsLootView::refreshBofs);
    bar->addWidget(refreshBtn);
    layout->addLayout(bar);

    auto* splitter = new QSplitter(Qt::Vertical, page);

    m_bofModel = new QStandardItemModel(0, 5, splitter);
    m_bofModel->setHorizontalHeaderLabels({
        tr("ID"), tr("名称"), tr("大小"), tr("描述"), tr("创建时间")
    });

    m_bofTable = new QTableView(splitter);
    m_bofTable->setModel(m_bofModel);
    m_bofTable->setSelectionBehavior(QAbstractItemView::SelectRows);
    m_bofTable->setSelectionMode(QAbstractItemView::SingleSelection);
    m_bofTable->setEditTriggers(QAbstractItemView::NoEditTriggers);
    m_bofTable->setAlternatingRowColors(true);
    m_bofTable->setShowGrid(false);
    m_bofTable->verticalHeader()->setVisible(false);
    m_bofTable->verticalHeader()->setDefaultSectionSize(32);
    m_bofTable->horizontalHeader()->setStretchLastSection(true);

    m_bofResultsView = new QPlainTextEdit(splitter);
    m_bofResultsView->setReadOnly(true);
    m_bofResultsView->setFont(theme::Tokens::monoFont(9.0));
    m_bofResultsView->setPlaceholderText(tr("BOF 最近执行结果将显示在此..."));

    splitter->addWidget(m_bofTable);
    splitter->addWidget(m_bofResultsView);
    splitter->setStretchFactor(0, 2);
    splitter->setStretchFactor(1, 1);
    layout->addWidget(splitter, 1);
    return page;
}

QWidget* OpsLootView::createPivotingTab() {
    auto* page = new QWidget(this);
    auto* layout = new QVBoxLayout(page);
    layout->setContentsMargins(12, 12, 12, 12);
    layout->setSpacing(10);

    auto* bar = new QHBoxLayout();
    bar->addWidget(new QLabel(tr("SOCKS5 代理与反向端口转发会话"), page));
    bar->addStretch(1);
    auto* refreshBtn = new QPushButton(tr("刷新隧道状态"), page);
    connect(refreshBtn, &QPushButton::clicked, this, &OpsLootView::refreshPivoting);
    bar->addWidget(refreshBtn);
    layout->addLayout(bar);

    auto* splitter = new QSplitter(Qt::Vertical, page);

    m_socksModel = new QStandardItemModel(0, 5, splitter);
    m_socksModel->setHorizontalHeaderLabels({
        tr("ID"), tr("Beacon"), tr("监听地址"), tr("活跃连接"), tr("状态")
    });
    m_socksTable = new QTableView(splitter);
    m_socksTable->setModel(m_socksModel);
    m_socksTable->setSelectionBehavior(QAbstractItemView::SelectRows);
    m_socksTable->setEditTriggers(QAbstractItemView::NoEditTriggers);
    m_socksTable->setAlternatingRowColors(true);
    m_socksTable->setShowGrid(false);
    m_socksTable->verticalHeader()->setVisible(false);
    m_socksTable->verticalHeader()->setDefaultSectionSize(30);
    m_socksTable->horizontalHeader()->setStretchLastSection(true);
    m_socksTable->setItemDelegateForColumn(4, new theme::PillDelegate(m_socksTable));

    m_rportfwdModel = new QStandardItemModel(0, 4, splitter);
    m_rportfwdModel->setHorizontalHeaderLabels({
        tr("Beacon"), tr("本地端口"), tr("转发目标"), tr("状态")
    });
    m_rportfwdTable = new QTableView(splitter);
    m_rportfwdTable->setModel(m_rportfwdModel);
    m_rportfwdTable->setSelectionBehavior(QAbstractItemView::SelectRows);
    m_rportfwdTable->setEditTriggers(QAbstractItemView::NoEditTriggers);
    m_rportfwdTable->setAlternatingRowColors(true);
    m_rportfwdTable->setShowGrid(false);
    m_rportfwdTable->verticalHeader()->setVisible(false);
    m_rportfwdTable->verticalHeader()->setDefaultSectionSize(30);
    m_rportfwdTable->horizontalHeader()->setStretchLastSection(true);
    m_rportfwdTable->setItemDelegateForColumn(3, new theme::PillDelegate(m_rportfwdTable));

    splitter->addWidget(m_socksTable);
    splitter->addWidget(m_rportfwdTable);
    layout->addWidget(splitter, 1);
    return page;
}

QWidget* OpsLootView::createOpsecTab() {
    auto* page = new QWidget(this);
    auto* layout = new QVBoxLayout(page);
    layout->setContentsMargins(12, 12, 12, 12);
    layout->setSpacing(10);

    auto* checkCard = new QFrame(page);
    checkCard->setStyleSheet(QStringLiteral(
        "QFrame { background-color: #FFFFFF; border: 1px solid #E5E7EB; border-radius: 6px; }"));
    auto* cardLayout = new QVBoxLayout(checkCard);
    cardLayout->setContentsMargins(12, 10, 12, 10);
    cardLayout->setSpacing(8);

    auto* inputsRow = new QHBoxLayout();
    m_opsecAgentEdit = new QLineEdit(checkCard);
    m_opsecAgentEdit->setPlaceholderText(tr("Beacon ID (可选)"));
    inputsRow->addWidget(m_opsecAgentEdit);

    m_opsecTaskTypeEdit = new QLineEdit(checkCard);
    m_opsecTaskTypeEdit->setPlaceholderText(tr("任务类型，如 shell / inject / creds"));
    inputsRow->addWidget(m_opsecTaskTypeEdit);

    m_opsecUserEdit = new QLineEdit(checkCard);
    m_opsecUserEdit->setPlaceholderText(tr("用户名"));
    inputsRow->addWidget(m_opsecUserEdit);

    m_opsecHostEdit = new QLineEdit(checkCard);
    m_opsecHostEdit->setPlaceholderText(tr("主机名"));
    inputsRow->addWidget(m_opsecHostEdit);

    m_opsecDaCheck = new QCheckBox(tr("域管 (DA)"), checkCard);
    inputsRow->addWidget(m_opsecDaCheck);

    auto* checkBtn = new QPushButton(tr("执行 OPSEC 预检"), checkCard);
    checkBtn->setProperty("primary", true);
    connect(checkBtn, &QPushButton::clicked, this, &OpsLootView::onRunOpsecCheckClicked);
    inputsRow->addWidget(checkBtn);

    auto* refreshRulesBtn = new QPushButton(tr("刷新规则"), checkCard);
    connect(refreshRulesBtn, &QPushButton::clicked, this, &OpsLootView::refreshOpsecRules);
    inputsRow->addWidget(refreshRulesBtn);
    cardLayout->addLayout(inputsRow);

    m_opsecResultLabel = new QLabel(tr("尚未运行 OPSEC 检查"), checkCard);
    m_opsecResultLabel->setStyleSheet(QStringLiteral("border: none; color: #4B5563;"));
    m_opsecResultLabel->setWordWrap(true);
    cardLayout->addWidget(m_opsecResultLabel);

    layout->addWidget(checkCard);

    m_opsecRulesModel = new QStandardItemModel(0, 4, page);
    m_opsecRulesModel->setHorizontalHeaderLabels({
        tr("规则名称"), tr("风险等级"), tr("状态"), tr("描述")
    });
    m_opsecRulesTable = new QTableView(page);
    m_opsecRulesTable->setModel(m_opsecRulesModel);
    m_opsecRulesTable->setSelectionBehavior(QAbstractItemView::SelectRows);
    m_opsecRulesTable->setEditTriggers(QAbstractItemView::NoEditTriggers);
    m_opsecRulesTable->setAlternatingRowColors(true);
    m_opsecRulesTable->setShowGrid(false);
    m_opsecRulesTable->verticalHeader()->setVisible(false);
    m_opsecRulesTable->verticalHeader()->setDefaultSectionSize(30);
    m_opsecRulesTable->horizontalHeader()->setStretchLastSection(true);
    m_opsecRulesTable->setItemDelegateForColumn(2, new theme::PillDelegate(m_opsecRulesTable));
    layout->addWidget(m_opsecRulesTable, 1);

    return page;
}

void OpsLootView::refreshCredentials() {
    if (!m_api) return;
    QPointer<OpsLootView> self(this);
    m_api->get(QStringLiteral("/credentials?format=json"),
               [self](const QByteArray& body, int status, const QString& err) {
                   if (!self) return;
                   if (status < 200 || status >= 300 || !err.isEmpty()) {
                       const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                       self->showErrorBanner(tr("加载凭据库失败：%1").arg(detail));
                       return;
                   }
                   bool ok = false;
                   const QJsonObject obj = unwrapObj(body, &ok);
                   if (!ok) {
                       self->showErrorBanner(tr("解析凭据库响应失败"));
                       return;
                   }
                   self->clearErrorBanner();
                   QJsonArray arr = obj.value(QStringLiteral("VaultEntries")).toArray();
                   if (arr.isEmpty()) arr = obj.value(QStringLiteral("vault_entries")).toArray();
                   self->m_credsModel->removeRows(0, self->m_credsModel->rowCount());
                   for (const QJsonValue& v : arr) {
                       if (!v.isObject()) continue;
                       const QJsonObject c = v.toObject();
                       const QString id = jsonId(c.value(QStringLiteral("id")));
                       QString secret = c.value(QStringLiteral("password")).toString();
                       if (secret.isEmpty()) secret = c.value(QStringLiteral("hash")).toString();
                       if (secret.isEmpty()) secret = c.value(QStringLiteral("secret")).toString();

                       auto* idItem = new QStandardItem(id);
                       idItem->setData(id, kRecordIdRole);
                       idItem->setFont(theme::Tokens::monoFont(9.0));
                       auto* domItem = new QStandardItem(c.value(QStringLiteral("domain")).toString());
                       auto* userItem = new QStandardItem(c.value(QStringLiteral("username")).toString());
                       auto* typeItem = new QStandardItem(c.value(QStringLiteral("type")).toString());
                       auto* secItem = new QStandardItem(self->m_showSecrets ? secret : QStringLiteral("********"));
                       secItem->setData(secret, kSecretRawRole);
                       secItem->setFont(theme::Tokens::monoFont(9.0));
                       auto* srcItem = new QStandardItem(c.value(QStringLiteral("source")).toString());

                       const bool confirmed = c.value(QStringLiteral("confirmed")).toBool();
                       auto* statusItem = new QStandardItem(confirmed ? tr("已确认") : tr("未确认"));
                       statusItem->setData(QVariant::fromValue(confirmed ? theme::PillKind::Online : theme::PillKind::Neutral), kPillKindRole);
                       statusItem->setTextAlignment(Qt::AlignCenter);

                       self->m_credsModel->appendRow({idItem, domItem, userItem, typeItem, secItem, srcItem, statusItem});
                   }
               });
}

void OpsLootView::refreshLoot() {
    if (!m_api) return;
    QPointer<OpsLootView> self(this);
    m_api->get(QStringLiteral("/loot?format=json"),
               [self](const QByteArray& body, int status, const QString& err) {
                   if (!self) return;
                   if (status < 200 || status >= 300 || !err.isEmpty()) {
                       const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                       self->showErrorBanner(tr("加载战果失败：%1").arg(detail));
                       return;
                   }
                   bool ok = false;
                   const QJsonObject obj = unwrapObj(body, &ok);
                   if (!ok) {
                       self->showErrorBanner(tr("解析战果响应失败"));
                       return;
                   }
                   self->clearErrorBanner();
                   self->m_lootModel->removeRows(0, self->m_lootModel->rowCount());

                   const QJsonArray shots = obj.value(QStringLiteral("Screenshots")).toArray();
                   for (const QJsonValue& v : shots) {
                       if (!v.isObject()) continue;
                       const QJsonObject s = v.toObject();
                       const QString agentId = s.value(QStringLiteral("agent_id")).toString();
                       const QString filename = s.value(QStringLiteral("filename")).toString();
                       const QString compositeId = QStringLiteral("screenshot:%1:%2").arg(agentId, filename);
                       auto* kindItem = new QStandardItem(tr("屏幕截图"));
                       kindItem->setData(compositeId, kRecordIdRole);
                       self->m_lootModel->appendRow({
                           kindItem,
                           new QStandardItem(agentId),
                           new QStandardItem(filename),
                           new QStandardItem(s.value(QStringLiteral("url")).toString()),
                           new QStandardItem(s.value(QStringLiteral("mod_time")).toString()),
                       });
                   }

                   auto appendTaskLoot = [self](const QJsonArray& arr, const QString& label, const QString& prefix) {
                       for (const QJsonValue& v : arr) {
                           if (!v.isObject()) continue;
                           const QJsonObject t = v.toObject();
                           const QString tid = jsonId(t.value(QStringLiteral("id")));
                           auto* kindItem = new QStandardItem(label);
                           kindItem->setData(QStringLiteral("%1:%2").arg(prefix, tid), kRecordIdRole);
                           self->m_lootModel->appendRow({
                               kindItem,
                               new QStandardItem(t.value(QStringLiteral("agent_id")).toString()),
                               new QStandardItem(t.value(QStringLiteral("command")).toString()),
                               new QStandardItem(t.value(QStringLiteral("result")).toString().left(120)),
                               new QStandardItem(t.value(QStringLiteral("created_at")).toString()),
                           });
                       }
                   };
                   appendTaskLoot(obj.value(QStringLiteral("KeylogTasks")).toArray(), tr("键盘记录"), QStringLiteral("keylog"));
                   appendTaskLoot(obj.value(QStringLiteral("DownloadTasks")).toArray(), tr("文件下载"), QStringLiteral("download"));
                   appendTaskLoot(obj.value(QStringLiteral("CompletedTransfers")).toArray(), tr("文件传输"), QStringLiteral("download:transfer"));
               });
}

void OpsLootView::refreshBofs() {
    if (!m_api) return;
    QPointer<OpsLootView> self(this);
    m_api->get(QStringLiteral("/api/bof/list"),
               [self](const QByteArray& body, int status, const QString& err) {
                   if (!self) return;
                   if (status < 200 || status >= 300 || !err.isEmpty()) {
                       const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                       self->showErrorBanner(tr("加载 BOF 模块失败：%1").arg(detail));
                       return;
                   }
                   bool ok = false;
                   const QJsonObject obj = unwrapObj(body, &ok);
                   if (!ok) {
                       self->showErrorBanner(tr("解析 BOF 列表响应失败"));
                       return;
                   }
                   self->clearErrorBanner();
                   const QJsonArray arr = obj.value(QStringLiteral("bofs")).toArray();
                   self->m_bofModel->removeRows(0, self->m_bofModel->rowCount());
                   for (const QJsonValue& v : arr) {
                       if (!v.isObject()) continue;
                       const QJsonObject b = v.toObject();
                       const QString id = jsonId(b.value(QStringLiteral("id")));
                       auto* idItem = new QStandardItem(id);
                       idItem->setData(id, kRecordIdRole);
                       idItem->setFont(theme::Tokens::monoFont(9.0));
                       self->m_bofModel->appendRow({
                           idItem,
                           new QStandardItem(b.value(QStringLiteral("name")).toString()),
                           new QStandardItem(QString::number(b.value(QStringLiteral("size")).toInteger())),
                           new QStandardItem(b.value(QStringLiteral("description")).toString()),
                           new QStandardItem(b.value(QStringLiteral("created_at")).toString()),
                       });
                   }
               });

    m_api->get(QStringLiteral("/api/bof/results"),
               [self](const QByteArray& body, int status, const QString& err) {
                   if (!self) return;
                   if (status < 200 || status >= 300 || !err.isEmpty()) {
                       const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                       self->showErrorBanner(tr("加载 BOF 结果失败：%1").arg(detail));
                       return;
                   }
                   self->m_bofResultsView->setPlainText(QString::fromUtf8(body));
               });
}

void OpsLootView::refreshPivoting() {
    if (!m_api) return;
    QPointer<OpsLootView> self(this);
    m_api->get(QStringLiteral("/socks/sessions"),
               [self](const QByteArray& body, int status, const QString& err) {
                   if (!self) return;
                   if (status < 200 || status >= 300 || !err.isEmpty()) {
                       const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                       self->showErrorBanner(tr("加载 SOCKS 会话失败：%1").arg(detail));
                       return;
                   }
                   bool ok = false;
                   const QJsonObject obj = unwrapObj(body, &ok);
                   if (!ok) return;
                   self->clearErrorBanner();
                   const QJsonArray arr = obj.value(QStringLiteral("sessions")).toArray();
                   self->m_socksModel->removeRows(0, self->m_socksModel->rowCount());
                   for (const QJsonValue& v : arr) {
                       if (!v.isObject()) continue;
                       const QJsonObject s = v.toObject();
                       const bool active = s.value(QStringLiteral("active")).toBool();
                       auto* stItem = new QStandardItem(active ? tr("活跃") : tr("停止"));
                       stItem->setData(QVariant::fromValue(active ? theme::PillKind::Online : theme::PillKind::Offline), kPillKindRole);
                       stItem->setTextAlignment(Qt::AlignCenter);
                       self->m_socksModel->appendRow({
                           new QStandardItem(jsonId(s.value(QStringLiteral("id")))),
                           new QStandardItem(s.value(QStringLiteral("agent_id")).toString()),
                           new QStandardItem(QString::number(s.value(QStringLiteral("port")).toInt())),
                           new QStandardItem(QString::number(s.value(QStringLiteral("active_conn")).toInt())),
                           stItem,
                       });
                   }
               });

    m_api->get(QStringLiteral("/rportfwd/sessions"),
               [self](const QByteArray& body, int status, const QString& err) {
                   if (!self) return;
                   if (status < 200 || status >= 300 || !err.isEmpty()) {
                       const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                       self->showErrorBanner(tr("加载端口转发失败：%1").arg(detail));
                       return;
                   }
                   bool ok = false;
                   const QJsonObject obj = unwrapObj(body, &ok);
                   if (!ok) return;
                   const QJsonArray arr = obj.value(QStringLiteral("sessions")).toArray();
                   self->m_rportfwdModel->removeRows(0, self->m_rportfwdModel->rowCount());
                   for (const QJsonValue& v : arr) {
                       if (!v.isObject()) continue;
                       const QJsonObject r = v.toObject();
                       const bool active = r.value(QStringLiteral("active")).toBool();
                       auto* stItem = new QStandardItem(active ? tr("活跃") : tr("停止"));
                       stItem->setData(QVariant::fromValue(active ? theme::PillKind::Online : theme::PillKind::Offline), kPillKindRole);
                       stItem->setTextAlignment(Qt::AlignCenter);
                       self->m_rportfwdModel->appendRow({
                           new QStandardItem(r.value(QStringLiteral("agent_id")).toString()),
                           new QStandardItem(QString::number(r.value(QStringLiteral("local_port")).toInt())),
                           new QStandardItem(r.value(QStringLiteral("forward_to")).toString()),
                           stItem,
                       });
                   }
               });
}

void OpsLootView::refreshOpsecRules() {
    if (!m_api) return;
    QPointer<OpsLootView> self(this);
    m_api->get(QStringLiteral("/api/opsec/rules"),
               [self](const QByteArray& body, int status, const QString& err) {
                   if (!self) return;
                   if (status < 200 || status >= 300 || !err.isEmpty()) {
                       const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                       self->showErrorBanner(tr("加载 OPSEC 规则失败：%1").arg(detail));
                       return;
                   }
                   bool ok = false;
                   const QJsonObject obj = unwrapObj(body, &ok);
                   if (!ok) return;
                   self->clearErrorBanner();
                   const QJsonArray arr = obj.value(QStringLiteral("rules")).toArray();
                   self->m_opsecRulesModel->removeRows(0, self->m_opsecRulesModel->rowCount());
                   for (const QJsonValue& v : arr) {
                       if (!v.isObject()) continue;
                       const QJsonObject r = v.toObject();
                       const bool enabled = r.value(QStringLiteral("enabled")).toBool(true);
                       auto* stItem = new QStandardItem(enabled ? tr("启用") : tr("禁用"));
                       stItem->setData(QVariant::fromValue(enabled ? theme::PillKind::Online : theme::PillKind::Neutral), kPillKindRole);
                       stItem->setTextAlignment(Qt::AlignCenter);
                       self->m_opsecRulesModel->appendRow({
                           new QStandardItem(r.value(QStringLiteral("name")).toString()),
                           new QStandardItem(QString::number(r.value(QStringLiteral("risk_level")).toInt())),
                           stItem,
                           new QStandardItem(r.value(QStringLiteral("description")).toString()),
                       });
                   }
               });
}

void OpsLootView::onAddCredentialClicked() {
    QDialog dlg(this);
    dlg.setWindowTitle(tr("新增凭据"));
    auto* form = new QFormLayout(&dlg);
    auto* domEdit = new QLineEdit(&dlg);
    auto* userEdit = new QLineEdit(&dlg);
    auto* passEdit = new QLineEdit(&dlg);
    auto* hashEdit = new QLineEdit(&dlg);
    auto* typeCombo = new QComboBox(&dlg);
    typeCombo->addItems({QStringLiteral("cleartext"), QStringLiteral("ntlm"), QStringLiteral("kerberos"), QStringLiteral("token")});
    form->addRow(tr("域 / 主机"), domEdit);
    form->addRow(tr("用户名"), userEdit);
    form->addRow(tr("明文密码"), passEdit);
    form->addRow(tr("Hash"), hashEdit);
    form->addRow(tr("类型"), typeCombo);
    auto* btns = new QDialogButtonBox(QDialogButtonBox::Ok | QDialogButtonBox::Cancel, &dlg);
    connect(btns, &QDialogButtonBox::accepted, &dlg, &QDialog::accept);
    connect(btns, &QDialogButtonBox::rejected, &dlg, &QDialog::reject);
    form->addRow(btns);

    if (dlg.exec() != QDialog::Accepted || !m_api) return;

    QUrlQuery q;
    q.addQueryItem(QStringLiteral("domain"), domEdit->text().trimmed());
    q.addQueryItem(QStringLiteral("username"), userEdit->text().trimmed());
    q.addQueryItem(QStringLiteral("password"), passEdit->text());
    q.addQueryItem(QStringLiteral("hash"), hashEdit->text().trimmed());
    q.addQueryItem(QStringLiteral("type"), typeCombo->currentText());

    QPointer<OpsLootView> self(this);
    m_api->postRaw(QStringLiteral("/credentials/add"),
                   q.toString(QUrl::FullyEncoded).toUtf8(),
                   QStringLiteral("application/x-www-form-urlencoded"),
                   [self](const QByteArray&, int status, const QString& err) {
                       if (!self) return;
                       if (status < 200 || status >= 300 || !err.isEmpty()) {
                           const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                           self->showErrorBanner(tr("添加凭据失败：%1").arg(detail));
                           return;
                       }
                       self->clearErrorBanner();
                       self->refreshCredentials();
                   });
}

void OpsLootView::onConfirmCredentialClicked() {
    const QString id = selectedRowId(m_credsTable, m_credsModel);
    if (id.isEmpty() || !m_api) return;
    QPointer<OpsLootView> self(this);
    m_api->postJson(QStringLiteral("/credentials/%1/confirm").arg(id), QJsonObject{},
                    [self](const QByteArray&, int status, const QString& err) {
                        if (!self) return;
                        if (status < 200 || status >= 300 || !err.isEmpty()) {
                            const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                            self->showErrorBanner(tr("更新凭据状态失败：%1").arg(detail));
                            return;
                        }
                        self->clearErrorBanner();
                        self->refreshCredentials();
                    });
}

void OpsLootView::onDeleteCredentialClicked() {
    const QString id = selectedRowId(m_credsTable, m_credsModel);
    if (id.isEmpty() || !m_api) return;
    QPointer<OpsLootView> self(this);
    m_api->deleteReq(QStringLiteral("/credentials/%1").arg(id),
                     [self](const QByteArray&, int status, const QString& err) {
                         if (!self) return;
                         if (status < 200 || status >= 300 || !err.isEmpty()) {
                             const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                             self->showErrorBanner(tr("删除凭据失败：%1").arg(detail));
                             return;
                         }
                         self->clearErrorBanner();
                         self->refreshCredentials();
                     });
}

void OpsLootView::onToggleSecretVisibility(bool show) {
    m_showSecrets = show;
    for (int r = 0; r < m_credsModel->rowCount(); ++r) {
        if (QStandardItem* item = m_credsModel->item(r, 4)) {
            const QString raw = item->data(kSecretRawRole).toString();
            item->setText(show ? raw : QStringLiteral("********"));
        }
    }
}

void OpsLootView::onLootBulkDeleteClicked() {
    if (!m_api) return;
    const auto rows = m_lootTable->selectionModel()->selectedRows();
    if (rows.isEmpty()) return;

    QJsonArray ids;
    for (const QModelIndex& idx : rows) {
        if (QStandardItem* item = m_lootModel->item(idx.row(), 0)) {
            const QString id = item->data(kRecordIdRole).toString();
            if (!id.isEmpty()) ids.append(id);
        }
    }
    if (ids.isEmpty()) return;

    QPointer<OpsLootView> self(this);
    m_api->postJson(QStringLiteral("/loot/bulk-delete"),
                    QJsonObject{{QStringLiteral("ids"), ids}},
                    [self](const QByteArray&, int status, const QString& err) {
                        if (!self) return;
                        if (status < 200 || status >= 300 || !err.isEmpty()) {
                            const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                            self->showErrorBanner(tr("批量删除战果失败：%1").arg(detail));
                            return;
                        }
                        self->clearErrorBanner();
                        self->refreshLoot();
                    });
}

void OpsLootView::onRunBofClicked() {
    const QString bofId = selectedRowId(m_bofTable, m_bofModel);
    if (bofId.isEmpty() || !m_api) return;

    QStringList beaconIds;
    if (m_state) {
        for (const core::Beacon& b : m_state->beacons()) {
            beaconIds.append(b.id);
        }
    }
    if (beaconIds.isEmpty()) {
        showErrorBanner(tr("当前没有可用 Beacon"));
        return;
    }

    bool ok = false;
    const QString agentId = QInputDialog::getItem(this, tr("执行 BOF"), tr("目标 Beacon："),
                                                  beaconIds, 0, true, &ok);
    if (!ok || agentId.trimmed().isEmpty()) return;
    const QString args = QInputDialog::getText(this, tr("执行 BOF"), tr("BOF 参数（可选）："),
                                               QLineEdit::Normal, QString(), &ok);
    if (!ok) return;

    QUrlQuery q;
    q.addQueryItem(QStringLiteral("agent_id"), agentId.trimmed());
    q.addQueryItem(QStringLiteral("args"), args);

    QPointer<OpsLootView> self(this);
    m_api->postRaw(QStringLiteral("/api/bof/%1/run").arg(bofId),
                   q.toString(QUrl::FullyEncoded).toUtf8(),
                   QStringLiteral("application/x-www-form-urlencoded"),
                   [self](const QByteArray&, int status, const QString& err) {
                       if (!self) return;
                       if (status < 200 || status >= 300 || !err.isEmpty()) {
                           const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                           self->showErrorBanner(tr("执行 BOF 失败：%1").arg(detail));
                           return;
                       }
                       self->clearErrorBanner();
                       self->refreshBofs();
                   });
}

void OpsLootView::onDeleteBofClicked() {
    const QString bofId = selectedRowId(m_bofTable, m_bofModel);
    if (bofId.isEmpty() || !m_api) return;
    QPointer<OpsLootView> self(this);
    m_api->deleteReq(QStringLiteral("/api/bof/%1").arg(bofId),
                     [self](const QByteArray&, int status, const QString& err) {
                         if (!self) return;
                         if (status < 200 || status >= 300 || !err.isEmpty()) {
                             const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                             self->showErrorBanner(tr("删除 BOF 失败：%1").arg(detail));
                             return;
                         }
                         self->clearErrorBanner();
                         self->refreshBofs();
                     });
}

void OpsLootView::onRunOpsecCheckClicked() {
    if (!m_api) return;
    const QJsonObject payload{
        {QStringLiteral("agent_id"), m_opsecAgentEdit->text().trimmed()},
        {QStringLiteral("task_type"), m_opsecTaskTypeEdit->text().trimmed()},
        {QStringLiteral("username"), m_opsecUserEdit->text().trimmed()},
        {QStringLiteral("hostname"), m_opsecHostEdit->text().trimmed()},
        {QStringLiteral("is_da"), m_opsecDaCheck->isChecked()},
    };

    QPointer<OpsLootView> self(this);
    m_api->postJson(QStringLiteral("/api/opsec/check"), payload,
                    [self](const QByteArray& body, int status, const QString& err) {
                        if (!self) return;
                        if (status < 200 || status >= 300 || !err.isEmpty()) {
                            const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                            self->showErrorBanner(tr("OPSEC 预检失败：%1").arg(detail));
                            return;
                        }
                        bool ok = false;
                        const QJsonObject obj = unwrapObj(body, &ok);
                        if (!ok) return;
                        self->clearErrorBanner();
                        const bool allowed = obj.value(QStringLiteral("allowed")).toBool();
                        const QString msgs = obj.value(QStringLiteral("messages")).toString();
                        self->m_opsecResultLabel->setText(
                            allowed ? tr("预检通过：%1").arg(msgs.isEmpty() ? tr("无风险告警") : msgs)
                                    : tr("预检拦截：%1").arg(msgs));
                        self->m_opsecResultLabel->setStyleSheet(
                            allowed ? QStringLiteral("border: none; color: #047857; font-weight: 600;")
                                    : QStringLiteral("border: none; color: #B91C1C; font-weight: 600;"));
                    });
}

QString OpsLootView::selectedRowId(QTableView* table, QStandardItemModel* model) const {
    if (!table || !model) return {};
    const auto rows = table->selectionModel()->selectedRows();
    if (rows.isEmpty()) return {};
    const QStandardItem* item = model->item(rows.first().row(), 0);
    return item ? item->data(kRecordIdRole).toString() : QString();
}

void OpsLootView::showErrorBanner(const QString& message) {
    if (!m_errorBanner || !m_errorLabel) return;
    m_errorLabel->setText(message);
    m_errorBanner->show();
}

void OpsLootView::clearErrorBanner() {
    if (!m_errorBanner) return;
    m_errorBanner->hide();
    if (m_errorLabel) m_errorLabel->clear();
}

} // namespace sovereign::ui
