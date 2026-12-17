#include "ui/views/infra_payloads_view.h"

#include "core/app_state.h"
#include "net/transport_iface.h"
#include "ui/dialogs/listener_dialog.h"
#include "ui/dialogs/payload_dialog.h"
#include "ui/theme/pill_delegate.h"
#include "ui/theme/theme_tokens.h"

#include <QAbstractItemView>
#include <QFile>
#include <QFileDialog>
#include <QFrame>
#include <QHBoxLayout>
#include <QHeaderView>
#include <QInputDialog>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QJsonParseError>
#include <QLabel>
#include <QListWidget>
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
#include <QUrl>
#include <QVBoxLayout>

namespace sovereign::ui {
namespace {

constexpr int kPillKindRole = Qt::UserRole + 1;
constexpr int kRecordIdRole = Qt::UserRole + 2;

QJsonObject unwrapObject(const QByteArray& body, bool* ok = nullptr) {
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

theme::PillKind listenerStatusPill(const QString& status) {
    const QString s = status.trimmed().toLower();
    if (s == QLatin1String("stopped") || s == QLatin1String("offline") || s == QLatin1String("error")) {
        return theme::PillKind::Offline;
    }
    return theme::PillKind::Online;
}

theme::PillKind buildStatusPill(const QString& status) {
    const QString s = status.trimmed().toLower();
    if (s == QLatin1String("success") || s == QLatin1String("completed")) return theme::PillKind::Online;
    if (s == QLatin1String("building") || s == QLatin1String("pending")) return theme::PillKind::Sleep;
    if (s == QLatin1String("failed") || s == QLatin1String("error")) return theme::PillKind::Offline;
    return theme::PillKind::Neutral;
}

} // namespace

InfraPayloadsView::InfraPayloadsView(core::AppState* state,
                                     net::TransportIface* api,
                                     QWidget* parent)
    : QWidget(parent),
      m_state(state),
      m_api(api) {
    setProperty("surface", QStringLiteral("canvas"));
    setupUi();

    if (m_state) {
        connect(m_state, &core::AppState::listenersChanged, this, &InfraPayloadsView::syncListenersFromState);
        syncListenersFromState();
    }
}

void InfraPayloadsView::setupUi() {
    auto* root = new QVBoxLayout(this);
    root->setContentsMargins(16, 14, 16, 14);
    root->setSpacing(10);

    m_errorBanner = new QFrame(this);
    m_errorBanner->setObjectName(QStringLiteral("infraErrorBanner"));
    m_errorBanner->setStyleSheet(QStringLiteral(
        "#infraErrorBanner { background-color: #FEF2F2; border: 1px solid #FECACA; border-radius: 6px; }"));
    auto* errLayout = new QHBoxLayout(m_errorBanner);
    errLayout->setContentsMargins(10, 6, 10, 6);
    m_errorLabel = new QLabel(m_errorBanner);
    m_errorLabel->setObjectName(QStringLiteral("infraErrorLabel"));
    m_errorLabel->setStyleSheet(QStringLiteral("color: #B91C1C; font-weight: 500;"));
    m_errorLabel->setWordWrap(true);
    errLayout->addWidget(m_errorLabel, 1);
    auto* errClose = new QToolButton(m_errorBanner);
    errClose->setText(tr("关闭"));
    errClose->setStyleSheet(QStringLiteral("color: #B91C1C;"));
    connect(errClose, &QToolButton::clicked, this, &InfraPayloadsView::clearErrorBanner);
    errLayout->addWidget(errClose);
    m_errorBanner->hide();
    root->addWidget(m_errorBanner);

    m_tabs = new QTabWidget(this);
    m_tabs->setObjectName(QStringLiteral("infraTabs"));
    m_tabs->addTab(createListenersTab(), tr("监听器 (Listeners)"));
    m_tabs->addTab(createPayloadsTab(), tr("载荷生成 (Payloads)"));
    m_tabs->addTab(createProfilesTab(), tr("Malleable Profiles"));
    root->addWidget(m_tabs, 1);
}

QWidget* InfraPayloadsView::createListenersTab() {
    auto* page = new QWidget(this);
    auto* layout = new QVBoxLayout(page);
    layout->setContentsMargins(12, 12, 12, 12);
    layout->setSpacing(10);

    auto* bar = new QHBoxLayout();
    bar->setSpacing(8);
    auto* newBtn = new QPushButton(tr("新建监听器"), page);
    newBtn->setObjectName(QStringLiteral("listenerNewBtn"));
    newBtn->setProperty("primary", true);
    connect(newBtn, &QPushButton::clicked, this, &InfraPayloadsView::onCreateListenerClicked);
    bar->addWidget(newBtn);

    auto* startBtn = new QPushButton(tr("启动"), page);
    connect(startBtn, &QPushButton::clicked, this, &InfraPayloadsView::onStartListenerClicked);
    bar->addWidget(startBtn);

    auto* stopBtn = new QPushButton(tr("停止"), page);
    connect(stopBtn, &QPushButton::clicked, this, &InfraPayloadsView::onStopListenerClicked);
    bar->addWidget(stopBtn);

    auto* delBtn = new QPushButton(tr("删除"), page);
    connect(delBtn, &QPushButton::clicked, this, &InfraPayloadsView::onDeleteListenerClicked);
    bar->addWidget(delBtn);

    bar->addStretch(1);

    auto* refreshBtn = new QPushButton(tr("刷新"), page);
    connect(refreshBtn, &QPushButton::clicked, this, &InfraPayloadsView::refreshListeners);
    bar->addWidget(refreshBtn);
    layout->addLayout(bar);

    m_listenersModel = new QStandardItemModel(0, 6, page);
    m_listenersModel->setHorizontalHeaderLabels({
        tr("ID"), tr("名称"), tr("协议"), tr("绑定地址"), tr("端口"), tr("状态")
    });

    m_listenersTable = new QTableView(page);
    m_listenersTable->setModel(m_listenersModel);
    m_listenersTable->setSelectionBehavior(QAbstractItemView::SelectRows);
    m_listenersTable->setSelectionMode(QAbstractItemView::SingleSelection);
    m_listenersTable->setEditTriggers(QAbstractItemView::NoEditTriggers);
    m_listenersTable->setAlternatingRowColors(true);
    m_listenersTable->setShowGrid(false);
    m_listenersTable->verticalHeader()->setVisible(false);
    m_listenersTable->verticalHeader()->setDefaultSectionSize(32);
    m_listenersTable->horizontalHeader()->setStretchLastSection(true);
    m_listenersTable->setItemDelegateForColumn(5, new theme::PillDelegate(m_listenersTable));
    layout->addWidget(m_listenersTable, 1);

    return page;
}

QWidget* InfraPayloadsView::createPayloadsTab() {
    auto* page = new QWidget(this);
    auto* layout = new QVBoxLayout(page);
    layout->setContentsMargins(12, 12, 12, 12);
    layout->setSpacing(10);

    auto* bar = new QHBoxLayout();
    bar->setSpacing(8);
    auto* genBtn = new QPushButton(tr("生成新载荷"), page);
    genBtn->setObjectName(QStringLiteral("payloadOpenDialogBtn"));
    genBtn->setProperty("primary", true);
    connect(genBtn, &QPushButton::clicked, this, &InfraPayloadsView::onGeneratePayloadClicked);
    bar->addWidget(genBtn);

    auto* downloadBtn = new QPushButton(tr("下载选中载荷"), page);
    connect(downloadBtn, &QPushButton::clicked, this, &InfraPayloadsView::onDownloadBuildClicked);
    bar->addWidget(downloadBtn);

    bar->addStretch(1);

    auto* refreshBtn = new QPushButton(tr("刷新构建历史"), page);
    connect(refreshBtn, &QPushButton::clicked, this, &InfraPayloadsView::refreshBuilds);
    bar->addWidget(refreshBtn);
    layout->addLayout(bar);

    m_buildsModel = new QStandardItemModel(0, 6, page);
    m_buildsModel->setHorizontalHeaderLabels({
        tr("Build ID"), tr("平台"), tr("格式"), tr("文件名"), tr("状态"), tr("创建时间")
    });

    m_buildsTable = new QTableView(page);
    m_buildsTable->setModel(m_buildsModel);
    m_buildsTable->setSelectionBehavior(QAbstractItemView::SelectRows);
    m_buildsTable->setSelectionMode(QAbstractItemView::SingleSelection);
    m_buildsTable->setEditTriggers(QAbstractItemView::NoEditTriggers);
    m_buildsTable->setAlternatingRowColors(true);
    m_buildsTable->setShowGrid(false);
    m_buildsTable->verticalHeader()->setVisible(false);
    m_buildsTable->verticalHeader()->setDefaultSectionSize(32);
    m_buildsTable->horizontalHeader()->setStretchLastSection(true);
    m_buildsTable->setItemDelegateForColumn(4, new theme::PillDelegate(m_buildsTable));
    layout->addWidget(m_buildsTable, 1);

    return page;
}

QWidget* InfraPayloadsView::createProfilesTab() {
    auto* page = new QWidget(this);
    auto* layout = new QVBoxLayout(page);
    layout->setContentsMargins(12, 12, 12, 12);
    layout->setSpacing(10);

    auto* bar = new QHBoxLayout();
    auto* refreshBtn = new QPushButton(tr("刷新列表"), page);
    connect(refreshBtn, &QPushButton::clicked, this, &InfraPayloadsView::refreshProfiles);
    bar->addWidget(refreshBtn);

    auto* validateBtn = new QPushButton(tr("校验语法"), page);
    connect(validateBtn, &QPushButton::clicked, this, &InfraPayloadsView::onValidateProfileClicked);
    bar->addWidget(validateBtn);

    auto* saveBtn = new QPushButton(tr("保存 Profile"), page);
    saveBtn->setProperty("primary", true);
    connect(saveBtn, &QPushButton::clicked, this, &InfraPayloadsView::onSaveProfileClicked);
    bar->addWidget(saveBtn);

    auto* delBtn = new QPushButton(tr("删除"), page);
    connect(delBtn, &QPushButton::clicked, this, &InfraPayloadsView::onDeleteProfileClicked);
    bar->addWidget(delBtn);

    bar->addStretch(1);
    m_profileStatusLabel = new QLabel(page);
    m_profileStatusLabel->setProperty("role", QStringLiteral("muted"));
    bar->addWidget(m_profileStatusLabel);
    layout->addLayout(bar);

    auto* splitter = new QSplitter(Qt::Horizontal, page);
    m_profilesList = new QListWidget(splitter);
    connect(m_profilesList, &QListWidget::currentRowChanged, this, &InfraPayloadsView::onProfileSelectionChanged);

    m_profileEditor = new QPlainTextEdit(splitter);
    m_profileEditor->setFont(theme::Tokens::monoFont(9.5));
    m_profileEditor->setPlaceholderText(tr("选择左侧 Malleable Profile 查看或编辑 JSON / CS 配置..."));

    splitter->addWidget(m_profilesList);
    splitter->addWidget(m_profileEditor);
    splitter->setStretchFactor(0, 1);
    splitter->setStretchFactor(1, 3);
    layout->addWidget(splitter, 1);

    return page;
}

void InfraPayloadsView::syncListenersFromState() {
    m_listenersModel->removeRows(0, m_listenersModel->rowCount());
    if (!m_state) return;

    for (const core::Listener& l : m_state->listeners()) {
        auto* idItem = new QStandardItem(l.id);
        idItem->setData(l.id, kRecordIdRole);
        idItem->setFont(theme::Tokens::monoFont(9.0));

        auto* nameItem = new QStandardItem(l.name);
        auto* protoItem = new QStandardItem(l.protocol);
        auto* hostItem = new QStandardItem(l.host);
        hostItem->setFont(theme::Tokens::monoFont(9.0));
        auto* portItem = new QStandardItem(QString::number(l.port));
        portItem->setFont(theme::Tokens::monoFont(9.0));

        const QString statusText = l.status.isEmpty() ? QStringLiteral("running") : l.status;
        auto* statusItem = new QStandardItem(statusText);
        statusItem->setData(QVariant::fromValue(listenerStatusPill(statusText)), kPillKindRole);
        statusItem->setTextAlignment(Qt::AlignCenter);

        m_listenersModel->appendRow({idItem, nameItem, protoItem, hostItem, portItem, statusItem});
    }
}

void InfraPayloadsView::refreshListeners() {
    if (!m_api) return;
    QPointer<InfraPayloadsView> self(this);
    m_api->get(QStringLiteral("/api/listeners"),
               [self](const QByteArray& body, int status, const QString& err) {
                   if (!self) return;
                   if (status < 200 || status >= 300 || !err.isEmpty()) {
                       const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                       self->showErrorBanner(tr("加载监听器失败：%1").arg(detail));
                       return;
                   }
                   bool ok = false;
                   const QJsonObject obj = unwrapObject(body, &ok);
                   if (!ok) {
                       self->showErrorBanner(tr("解析监听器列表失败"));
                       return;
                   }
                   self->clearErrorBanner();
                   const QJsonArray arr = obj.value(QStringLiteral("listeners")).toArray();
                   QList<core::Listener> list;
                   list.reserve(arr.size());
                   for (const QJsonValue& val : arr) {
                       if (val.isObject()) {
                           list.append(core::Listener::fromJson(val.toObject()));
                       }
                   }
                   if (self->m_state) {
                       self->m_state->setListeners(list);
                   }
               });
}

void InfraPayloadsView::refreshBuilds() {
    if (!m_api) return;
    QPointer<InfraPayloadsView> self(this);
    m_api->get(QStringLiteral("/builds?format=json"),
               [self](const QByteArray& body, int status, const QString& err) {
                   if (!self) return;
                   if (status < 200 || status >= 300 || !err.isEmpty()) {
                       const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                       self->showErrorBanner(tr("加载构建日志失败：%1").arg(detail));
                       return;
                   }
                   bool ok = false;
                   const QJsonObject obj = unwrapObject(body, &ok);
                   if (!ok) {
                       self->showErrorBanner(tr("解析构建日志响应失败"));
                       return;
                   }
                   self->clearErrorBanner();
                   QJsonArray logs = obj.value(QStringLiteral("Logs")).toArray();
                   if (logs.isEmpty()) {
                       logs = obj.value(QStringLiteral("logs")).toArray();
                   }
                   self->m_buildsModel->removeRows(0, self->m_buildsModel->rowCount());
                   for (const QJsonValue& val : logs) {
                       if (!val.isObject()) continue;
                       const QJsonObject r = val.toObject();
                       const QString bid = QString::number(r.value(QStringLiteral("id")).toInteger());
                       auto* idItem = new QStandardItem(bid);
                       idItem->setData(bid, kRecordIdRole);
                       idItem->setFont(theme::Tokens::monoFont(9.0));
                       auto* platItem = new QStandardItem(r.value(QStringLiteral("platform")).toString());
                       auto* fmtItem = new QStandardItem(r.value(QStringLiteral("format")).toString());
                       auto* fileItem = new QStandardItem(r.value(QStringLiteral("filename")).toString());
                       const QString st = r.value(QStringLiteral("status")).toString();
                       auto* statusItem = new QStandardItem(st);
                       statusItem->setData(QVariant::fromValue(buildStatusPill(st)), kPillKindRole);
                       statusItem->setTextAlignment(Qt::AlignCenter);
                       auto* tsItem = new QStandardItem(r.value(QStringLiteral("created_at")).toString());
                       self->m_buildsModel->appendRow({idItem, platItem, fmtItem, fileItem, statusItem, tsItem});
                   }
               });
}

void InfraPayloadsView::refreshProfiles() {
    if (!m_api) return;
    QPointer<InfraPayloadsView> self(this);
    m_api->get(QStringLiteral("/api/generate/profiles"),
               [self](const QByteArray& body, int status, const QString& err) {
                   if (!self) return;
                   if (status < 200 || status >= 300 || !err.isEmpty()) {
                       const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                       self->showErrorBanner(tr("加载 Profiles 失败：%1").arg(detail));
                       return;
                   }
                   bool ok = false;
                   const QJsonObject obj = unwrapObject(body, &ok);
                   if (!ok) {
                       self->showErrorBanner(tr("解析 Profiles 响应失败"));
                       return;
                   }
                   self->clearErrorBanner();
                   self->m_profilesData = obj.value(QStringLiteral("profiles")).toArray();
                   self->m_profilesList->clear();
                   for (const QJsonValue& val : self->m_profilesData) {
                       if (!val.isObject()) continue;
                       const QJsonObject p = val.toObject();
                       const QString name = p.value(QStringLiteral("name")).toString();
                       const bool builtin = p.value(QStringLiteral("builtin")).toBool();
                       self->m_profilesList->addItem(builtin ? tr("%1 (内置)").arg(name) : name);
                   }
               });
}

QString InfraPayloadsView::selectedListenerId() const {
    const auto rows = m_listenersTable->selectionModel()->selectedRows();
    if (rows.isEmpty()) return {};
    return m_listenersModel->item(rows.first().row(), 0)->data(kRecordIdRole).toString();
}

QString InfraPayloadsView::selectedBuildId() const {
    const auto rows = m_buildsTable->selectionModel()->selectedRows();
    if (rows.isEmpty()) return {};
    return m_buildsModel->item(rows.first().row(), 0)->data(kRecordIdRole).toString();
}

void InfraPayloadsView::onCreateListenerClicked() {
    ListenerDialog dlg(this);
    QStringList profNames;
    for (const QJsonValue& val : m_profilesData) {
        if (val.isObject()) {
            const QString n = val.toObject().value(QStringLiteral("name")).toString();
            if (!n.isEmpty()) profNames.append(n);
        }
    }
    dlg.setAvailableProfiles(profNames);
    if (dlg.exec() != QDialog::Accepted || !m_api) return;

    QPointer<InfraPayloadsView> self(this);
    m_api->postJson(QStringLiteral("/api/listeners"), dlg.requestPayload(),
                    [self](const QByteArray&, int status, const QString& err) {
                        if (!self) return;
                        if (status < 200 || status >= 300 || !err.isEmpty()) {
                            const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                            self->showErrorBanner(tr("创建监听器失败：%1").arg(detail));
                            return;
                        }
                        self->clearErrorBanner();
                        self->refreshListeners();
                    });
}

void InfraPayloadsView::onStartListenerClicked() {
    const QString id = selectedListenerId();
    if (id.isEmpty() || !m_api) return;
    QPointer<InfraPayloadsView> self(this);
    m_api->postJson(QStringLiteral("/api/listeners/%1/enable").arg(id), QJsonObject{},
                    [self](const QByteArray&, int status, const QString& err) {
                        if (!self) return;
                        if (status < 200 || status >= 300 || !err.isEmpty()) {
                            const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                            self->showErrorBanner(tr("启动监听器失败：%1").arg(detail));
                            return;
                        }
                        self->clearErrorBanner();
                        self->refreshListeners();
                    });
}

void InfraPayloadsView::onStopListenerClicked() {
    const QString id = selectedListenerId();
    if (id.isEmpty() || !m_api) return;
    QPointer<InfraPayloadsView> self(this);
    m_api->postJson(QStringLiteral("/api/listeners/%1/disable").arg(id), QJsonObject{},
                    [self](const QByteArray&, int status, const QString& err) {
                        if (!self) return;
                        if (status < 200 || status >= 300 || !err.isEmpty()) {
                            const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                            self->showErrorBanner(tr("停止监听器失败：%1").arg(detail));
                            return;
                        }
                        self->clearErrorBanner();
                        self->refreshListeners();
                    });
}

void InfraPayloadsView::onDeleteListenerClicked() {
    const QString id = selectedListenerId();
    if (id.isEmpty() || !m_api) return;
    if (QMessageBox::question(this, tr("删除监听器"), tr("确定删除选中的监听器 #%1 吗？").arg(id)) != QMessageBox::Yes) {
        return;
    }
    QPointer<InfraPayloadsView> self(this);
    m_api->deleteReq(QStringLiteral("/api/listeners/%1").arg(id),
                     [self](const QByteArray&, int status, const QString& err) {
                         if (!self) return;
                         if (status < 200 || status >= 300 || !err.isEmpty()) {
                             const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                             self->showErrorBanner(tr("删除监听器失败：%1").arg(detail));
                             return;
                         }
                         self->clearErrorBanner();
                         self->refreshListeners();
                     });
}

void InfraPayloadsView::onGeneratePayloadClicked() {
    PayloadDialog dlg(m_state, m_api, this);
    connect(&dlg, &PayloadDialog::buildSubmitted, this, [this](const QString&) {
        refreshBuilds();
    });
    dlg.exec();
}

void InfraPayloadsView::onDownloadBuildClicked() {
    const QString id = selectedBuildId();
    if (id.isEmpty() || !m_api) return;
    const QString savePath = QFileDialog::getSaveFileName(this, tr("保存构建产物"), QStringLiteral("build-%1.bin").arg(id));
    if (savePath.isEmpty()) return;

    QPointer<InfraPayloadsView> self(this);
    m_api->get(QStringLiteral("/builds/%1/download").arg(id),
               [self, savePath](const QByteArray& body, int status, const QString& err) {
                   if (!self) return;
                   if (status < 200 || status >= 300 || !err.isEmpty()) {
                       const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                       self->showErrorBanner(tr("下载构建产物失败：%1").arg(detail));
                       return;
                   }
                   QFile file(savePath);
                   if (!file.open(QIODevice::WriteOnly)) {
                       self->showErrorBanner(tr("保存文件失败：%1").arg(file.errorString()));
                       return;
                   }
                   file.write(body);
                   self->clearErrorBanner();
               });
}

void InfraPayloadsView::onProfileSelectionChanged() {
    const int idx = m_profilesList->currentRow();
    if (idx < 0 || idx >= m_profilesData.size()) {
        m_profileEditor->clear();
        return;
    }
    const QJsonObject p = m_profilesData.at(idx).toObject();
    const QString src = p.value(QStringLiteral("source")).toString();
    if (!src.isEmpty()) {
        m_profileEditor->setPlainText(src);
    } else {
        m_profileEditor->setPlainText(QString::fromUtf8(QJsonDocument(p).toJson(QJsonDocument::Indented)));
    }
    m_profileStatusLabel->setText(p.value(QStringLiteral("name")).toString());
}

void InfraPayloadsView::onValidateProfileClicked() {
    if (!m_api) return;
    const QString content = m_profileEditor->toPlainText();
    QString profileName;
    const int idx = m_profilesList->currentRow();
    if (idx >= 0 && idx < m_profilesData.size()) {
        profileName = m_profilesData.at(idx).toObject().value(QStringLiteral("name")).toString();
    }
    const QJsonObject payload{
        {QStringLiteral("name"), profileName},
        {QStringLiteral("format"), QStringLiteral("auto")},
        {QStringLiteral("content"), content},
    };
    QPointer<InfraPayloadsView> self(this);
    m_api->postJson(QStringLiteral("/api/generate/profile/validate"),
                    payload,
                    [self](const QByteArray& body, int status, const QString& err) {
                        if (!self) return;
                        if (status < 200 || status >= 300 || !err.isEmpty()) {
                            const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                            self->showErrorBanner(tr("Profile 校验失败：%1").arg(detail));
                            self->m_profileStatusLabel->setText(tr("校验未通过"));
                            return;
                        }
                        bool ok = false;
                        const QJsonObject obj = unwrapObject(body, &ok);
                        if (!ok) {
                            self->showErrorBanner(tr("解析 Profile 校验结果失败"));
                            self->m_profileStatusLabel->setText(tr("校验未通过"));
                            return;
                        }
                        const bool valid = obj.value(QStringLiteral("valid")).toBool(true);
                        if (!valid) {
                            QStringList diagMsgs;
                            const QJsonArray diags = obj.value(QStringLiteral("diagnostics")).toArray();
                            for (const QJsonValue& dv : diags) {
                                if (dv.isObject()) {
                                    const QJsonObject d = dv.toObject();
                                    const QString msg = d.value(QStringLiteral("message")).toString();
                                    const int line = d.value(QStringLiteral("line")).toInt();
                                    if (!msg.isEmpty()) {
                                        diagMsgs.append(line > 0
                                                            ? QStringLiteral("L%1: %2").arg(line).arg(msg)
                                                            : msg);
                                    }
                                } else if (dv.isString() && !dv.toString().isEmpty()) {
                                    diagMsgs.append(dv.toString());
                                }
                            }
                            const QString detail = diagMsgs.isEmpty()
                                ? obj.value(QStringLiteral("error")).toString(tr("存在语法或语义错误"))
                                : diagMsgs.join(QStringLiteral("; "));
                            self->showErrorBanner(tr("Profile 校验未通过：%1").arg(detail));
                            self->m_profileStatusLabel->setText(tr("校验未通过"));
                            return;
                        }
                        self->clearErrorBanner();
                        self->m_profileStatusLabel->setText(tr("校验通过"));
                    });
}

void InfraPayloadsView::onSaveProfileClicked() {
    if (!m_api) return;
    const int idx = m_profilesList->currentRow();
    QString defaultName;
    if (idx >= 0 && idx < m_profilesData.size()) {
        defaultName = m_profilesData.at(idx).toObject().value(QStringLiteral("name")).toString();
    }
    bool ok = false;
    const QString name = QInputDialog::getText(this, tr("保存 Profile"), tr("Profile 名称："),
                                               QLineEdit::Normal, defaultName, &ok).trimmed();
    if (!ok || name.isEmpty()) return;

    const QString encodedName = QString::fromUtf8(QUrl::toPercentEncoding(name));
    QPointer<InfraPayloadsView> self(this);
    m_api->postRaw(QStringLiteral("/api/generate/profile?name=%1").arg(encodedName),
                   m_profileEditor->toPlainText().toUtf8(),
                   QStringLiteral("text/plain"),
                   [self, name](const QByteArray&, int status, const QString& err) {
                       if (!self) return;
                       if (status < 200 || status >= 300 || !err.isEmpty()) {
                           const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                           self->showErrorBanner(tr("保存 Profile 失败：%1").arg(detail));
                           return;
                       }
                       self->clearErrorBanner();
                       self->m_profileStatusLabel->setText(tr("已保存 %1").arg(name));
                       self->refreshProfiles();
                   });
}

void InfraPayloadsView::onDeleteProfileClicked() {
    if (!m_api) return;
    const int idx = m_profilesList->currentRow();
    if (idx < 0 || idx >= m_profilesData.size()) return;
    const QString name = m_profilesData.at(idx).toObject().value(QStringLiteral("name")).toString();
    if (name.isEmpty()) return;

    const QString encodedName = QString::fromUtf8(QUrl::toPercentEncoding(name));
    QPointer<InfraPayloadsView> self(this);
    m_api->deleteReq(QStringLiteral("/api/generate/profile/%1").arg(encodedName),
                     [self](const QByteArray&, int status, const QString& err) {
                         if (!self) return;
                         if (status < 200 || status >= 300 || !err.isEmpty()) {
                             const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                             self->showErrorBanner(tr("删除 Profile 失败：%1").arg(detail));
                             return;
                         }
                         self->clearErrorBanner();
                         self->refreshProfiles();
                     });
}

void InfraPayloadsView::showErrorBanner(const QString& message) {
    if (!m_errorBanner || !m_errorLabel) return;
    m_errorLabel->setText(message);
    m_errorBanner->show();
}

void InfraPayloadsView::clearErrorBanner() {
    if (!m_errorBanner) return;
    m_errorBanner->hide();
    if (m_errorLabel) m_errorLabel->clear();
}

} // namespace sovereign::ui
