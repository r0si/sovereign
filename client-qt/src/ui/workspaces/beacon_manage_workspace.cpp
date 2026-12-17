#include "ui/workspaces/beacon_manage_workspace.h"

#include "core/app_state.h"
#include "net/transport_iface.h"
#include "ui/theme/theme_tokens.h"

#include <QAbstractItemView>
#include <QComboBox>
#include <QDate>
#include <QDateEdit>
#include <QFormLayout>
#include <QFrame>
#include <QGridLayout>
#include <QHBoxLayout>
#include <QHeaderView>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QJsonParseError>
#include <QLabel>
#include <QLineEdit>
#include <QMenu>
#include <QPlainTextEdit>
#include <QPointer>
#include <QPushButton>
#include <QScrollArea>
#include <QSpinBox>
#include <QStandardItem>
#include <QStandardItemModel>
#include <QTabWidget>
#include <QTableView>
#include <QToolButton>
#include <QUrl>
#include <QUrlQuery>
#include <QVBoxLayout>

namespace sovereign::ui {
namespace {

constexpr int kTokenIdRole = Qt::UserRole + 1;

QString formatHttpError(int status, const QString& err) {
    if (!err.isEmpty()) {
        return err;
    }
    return QObject::tr("HTTP %1").arg(status);
}

QByteArray encodeFormUrlParams(const QList<QPair<QString, QString>>& fields) {
    QUrlQuery q;
    for (const auto& pair : fields) {
        q.addQueryItem(pair.first, pair.second);
    }
    return q.toString(QUrl::FullyEncoded).toUtf8();
}

QJsonDocument parseJsonDoc(const QByteArray& body) {
    QJsonParseError err{};
    const QJsonDocument doc = QJsonDocument::fromJson(body, &err);
    if (err.error != QJsonParseError::NoError) {
        return {};
    }
    return doc;
}

QJsonObject unwrapDataObject(const QByteArray& body) {
    const QJsonDocument doc = parseJsonDoc(body);
    if (!doc.isObject()) {
        return {};
    }
    const QJsonObject root = doc.object();
    if (root.value(QStringLiteral("data")).isObject()) {
        return root.value(QStringLiteral("data")).toObject();
    }
    return root;
}

QJsonArray unwrapDataArray(const QByteArray& body) {
    const QJsonDocument doc = parseJsonDoc(body);
    if (doc.isArray()) {
        return doc.array();
    }
    if (doc.isObject()) {
        const QJsonObject root = doc.object();
        if (root.value(QStringLiteral("data")).isArray()) {
            return root.value(QStringLiteral("data")).toArray();
        }
    }
    return {};
}

QFrame* makeSectionCard(const QString& title, QWidget* parent, QVBoxLayout** bodyLayoutOut = nullptr) {
    auto* card = new QFrame(parent);
    card->setProperty("panel", QStringLiteral("surface"));
    auto* layout = new QVBoxLayout(card);
    layout->setContentsMargins(12, 10, 12, 10);
    layout->setSpacing(8);

    auto* lbl = new QLabel(title, card);
    QFont f = theme::Tokens::uiFont(10.0);
    f.setWeight(QFont::DemiBold);
    lbl->setFont(f);
    layout->addWidget(lbl);

    if (bodyLayoutOut) {
        *bodyLayoutOut = layout;
    }
    return card;
}

} // namespace

BeaconManageWorkspace::BeaconManageWorkspace(const core::Beacon& beacon,
                                             core::AppState* state,
                                             net::TransportIface* api,
                                             QWidget* parent)
    : QWidget(parent),
      m_beacon(beacon),
      m_state(state),
      m_api(api) {
    setProperty("surface", QStringLiteral("canvas"));
    setMinimumHeight(280);

    setupUi();
    updateHeaderAndTrafficMeta();

    if (m_state) {
        connect(m_state, &core::AppState::taskUpdated,
                this, &BeaconManageWorkspace::onTaskUpdated);
        connect(m_state, &core::AppState::beaconUpserted,
                this, &BeaconManageWorkspace::onBeaconUpserted);
    }

    if (m_api && !m_beacon.id.isEmpty()) {
        loadAgentConfig();
        refreshTokens();
        refreshTimeline();
    }
}

void BeaconManageWorkspace::setupUi() {
    auto* rootLayout = new QVBoxLayout(this);
    rootLayout->setContentsMargins(10, 8, 10, 8);
    rootLayout->setSpacing(6);

    auto* headerBar = new QFrame(this);
    headerBar->setProperty("panel", QStringLiteral("surface"));
    auto* hdrLayout = new QHBoxLayout(headerBar);
    hdrLayout->setContentsMargins(10, 6, 10, 6);
    hdrLayout->setSpacing(8);

    m_headerLabel = new QLabel(headerBar);
    QFont hdrFont = theme::Tokens::uiFont(10.0);
    hdrFont.setWeight(QFont::DemiBold);
    m_headerLabel->setFont(hdrFont);
    hdrLayout->addWidget(m_headerLabel);

    hdrLayout->addStretch(1);

    m_statusLabel = new QLabel(tr("就绪"), headerBar);
    m_statusLabel->setObjectName(QStringLiteral("manageStatusLabel"));
    m_statusLabel->setProperty("role", QStringLiteral("muted"));
    m_statusLabel->setFont(theme::Tokens::monoFont(8.5));
    hdrLayout->addWidget(m_statusLabel);

    rootLayout->addWidget(headerBar);

    m_errorBanner = new QFrame(this);
    m_errorBanner->setObjectName(QStringLiteral("manageErrorBanner"));
    m_errorBanner->setStyleSheet(QStringLiteral(
        "#manageErrorBanner { background-color: #FEF2F2; border: 1px solid #FECACA; border-radius: 6px; }"));
    auto* errLayout = new QHBoxLayout(m_errorBanner);
    errLayout->setContentsMargins(10, 6, 10, 6);
    errLayout->setSpacing(8);
    m_errorLabel = new QLabel(m_errorBanner);
    m_errorLabel->setObjectName(QStringLiteral("manageErrorLabel"));
    m_errorLabel->setStyleSheet(QStringLiteral("color: #B91C1C; font-weight: 500;"));
    m_errorLabel->setWordWrap(true);
    errLayout->addWidget(m_errorLabel, 1);
    auto* errCloseBtn = new QToolButton(m_errorBanner);
    errCloseBtn->setText(tr("关闭"));
    errCloseBtn->setStyleSheet(QStringLiteral("color: #B91C1C;"));
    connect(errCloseBtn, &QToolButton::clicked, this, &BeaconManageWorkspace::clearErrorBanner);
    errLayout->addWidget(errCloseBtn);
    m_errorBanner->hide();
    rootLayout->addWidget(m_errorBanner);

    m_tabs = new QTabWidget(this);
    m_tabs->setObjectName(QStringLiteral("manageTabs"));
    m_tabs->setDocumentMode(true);
    m_tabs->addTab(buildConfigTab(m_tabs), tr("配置"));
    m_tabs->addTab(buildPersistenceTab(m_tabs), tr("持久化"));
    m_tabs->addTab(buildTokenTab(m_tabs), tr("Token"));
    m_tabs->addTab(buildTrafficTab(m_tabs), tr("流量"));
    rootLayout->addWidget(m_tabs, 1);
}

QWidget* BeaconManageWorkspace::buildConfigTab(QWidget* parent) {
    auto* scroll = new QScrollArea(parent);
    scroll->setWidgetResizable(true);
    scroll->setFrameShape(QFrame::NoFrame);

    auto* content = new QWidget(scroll);
    content->setObjectName(QStringLiteral("manageConfigTab"));
    content->setProperty("surface", QStringLiteral("canvas"));
    auto* grid = new QGridLayout(content);
    grid->setContentsMargins(8, 8, 8, 8);
    grid->setSpacing(10);

    // Card 1: Sleep & Jitter
    QVBoxLayout* sleepCardLayout = nullptr;
    QFrame* sleepCard = makeSectionCard(tr("心跳周期 (Sleep / Jitter)"), content, &sleepCardLayout);
    auto* sleepForm = new QFormLayout();
    sleepForm->setSpacing(6);

    m_sleepSpin = new QSpinBox(sleepCard);
    m_sleepSpin->setObjectName(QStringLiteral("manageSleepSpin"));
    m_sleepSpin->setRange(1, 86400);
    m_sleepSpin->setSuffix(tr(" 秒"));
    m_sleepSpin->setValue(m_beacon.sleepSec > 0 ? m_beacon.sleepSec : 5);
    sleepForm->addRow(tr("Sleep 间隔:"), m_sleepSpin);

    m_jitterSpin = new QSpinBox(sleepCard);
    m_jitterSpin->setObjectName(QStringLiteral("manageJitterSpin"));
    m_jitterSpin->setRange(0, 100);
    m_jitterSpin->setSuffix(QStringLiteral(" %"));
    m_jitterSpin->setValue(std::clamp(m_beacon.jitterPct, 0, 100));
    sleepForm->addRow(tr("Jitter 抖动:"), m_jitterSpin);
    sleepCardLayout->addLayout(sleepForm);

    auto* sleepBtnRow = new QHBoxLayout();
    auto* refreshCfgBtn = new QPushButton(tr("读取当前配置"), sleepCard);
    refreshCfgBtn->setFixedHeight(26);
    connect(refreshCfgBtn, &QPushButton::clicked, this, &BeaconManageWorkspace::loadAgentConfig);
    sleepBtnRow->addWidget(refreshCfgBtn);

    m_applySleepBtn = new QPushButton(tr("应用 Sleep/Jitter"), sleepCard);
    m_applySleepBtn->setObjectName(QStringLiteral("manageApplySleepBtn"));
    m_applySleepBtn->setProperty("variant", QStringLiteral("primary"));
    m_applySleepBtn->setFixedHeight(26);
    connect(m_applySleepBtn, &QPushButton::clicked, this, &BeaconManageWorkspace::applySleepJitter);
    sleepBtnRow->addWidget(m_applySleepBtn);
    sleepBtnRow->addStretch(1);
    sleepCardLayout->addLayout(sleepBtnRow);
    grid->addWidget(sleepCard, 0, 0);

    // Card 2: Keep-Awake
    QVBoxLayout* awakeCardLayout = nullptr;
    QFrame* awakeCard = makeSectionCard(tr("防止休眠 (Keep-Awake)"), content, &awakeCardLayout);
    auto* awakeForm = new QFormLayout();
    awakeForm->setSpacing(6);
    m_keepAwakeSpin = new QSpinBox(awakeCard);
    m_keepAwakeSpin->setObjectName(QStringLiteral("manageKeepAwakeSpin"));
    m_keepAwakeSpin->setRange(1, 86400);
    m_keepAwakeSpin->setValue(300);
    m_keepAwakeSpin->setSuffix(tr(" 秒"));
    awakeForm->addRow(tr("保持唤醒时长:"), m_keepAwakeSpin);
    awakeCardLayout->addLayout(awakeForm);

    auto* awakeBtnRow = new QHBoxLayout();
    m_keepAwakeBtn = new QPushButton(tr("开启 Keep-Awake"), awakeCard);
    m_keepAwakeBtn->setObjectName(QStringLiteral("manageKeepAwakeBtn"));
    m_keepAwakeBtn->setProperty("variant", QStringLiteral("primary"));
    m_keepAwakeBtn->setFixedHeight(26);
    connect(m_keepAwakeBtn, &QPushButton::clicked, this, [this]() {
        sendKeepAwake(m_keepAwakeSpin ? m_keepAwakeSpin->value() : 300);
    });
    awakeBtnRow->addWidget(m_keepAwakeBtn);

    m_releaseAwakeBtn = new QPushButton(tr("立即释放 (0s)"), awakeCard);
    m_releaseAwakeBtn->setObjectName(QStringLiteral("manageReleaseAwakeBtn"));
    m_releaseAwakeBtn->setFixedHeight(26);
    connect(m_releaseAwakeBtn, &QPushButton::clicked, this, [this]() { sendKeepAwake(0); });
    awakeBtnRow->addWidget(m_releaseAwakeBtn);
    awakeBtnRow->addStretch(1);
    awakeCardLayout->addLayout(awakeBtnRow);
    grid->addWidget(awakeCard, 0, 1);

    // Card 3: Kill Date
    QVBoxLayout* killCardLayout = nullptr;
    QFrame* killCard = makeSectionCard(tr("自毁截止日期 (Kill Date)"), content, &killCardLayout);
    auto* killForm = new QFormLayout();
    killForm->setSpacing(6);
    m_killDateEdit = new QDateEdit(QDate::currentDate().addDays(30), killCard);
    m_killDateEdit->setObjectName(QStringLiteral("manageKillDateEdit"));
    m_killDateEdit->setCalendarPopup(true);
    m_killDateEdit->setDisplayFormat(QStringLiteral("yyyy-MM-dd"));
    killForm->addRow(tr("截止日期:"), m_killDateEdit);
    killCardLayout->addLayout(killForm);

    auto* killBtnRow = new QHBoxLayout();
    m_setKillDateBtn = new QPushButton(tr("设置 Kill Date"), killCard);
    m_setKillDateBtn->setObjectName(QStringLiteral("manageSetKillDateBtn"));
    m_setKillDateBtn->setProperty("variant", QStringLiteral("primary"));
    m_setKillDateBtn->setFixedHeight(26);
    connect(m_setKillDateBtn, &QPushButton::clicked, this, &BeaconManageWorkspace::setKillDate);
    killBtnRow->addWidget(m_setKillDateBtn);

    m_clearKillDateBtn = new QPushButton(tr("清除 Kill Date"), killCard);
    m_clearKillDateBtn->setObjectName(QStringLiteral("manageClearKillDateBtn"));
    m_clearKillDateBtn->setFixedHeight(26);
    connect(m_clearKillDateBtn, &QPushButton::clicked, this, &BeaconManageWorkspace::clearKillDate);
    killBtnRow->addWidget(m_clearKillDateBtn);
    killBtnRow->addStretch(1);
    killCardLayout->addLayout(killBtnRow);
    grid->addWidget(killCard, 1, 0);

    // Card 4: Transport Migration
    QVBoxLayout* transCardLayout = nullptr;
    QFrame* transCard = makeSectionCard(tr("通信协议迁移 (Transport)"), content, &transCardLayout);
    auto* transForm = new QFormLayout();
    transForm->setSpacing(6);

    m_transportCombo = new QComboBox(transCard);
    m_transportCombo->setObjectName(QStringLiteral("manageTransportCombo"));
    m_transportCombo->addItems({
        QStringLiteral("https"),
        QStringLiteral("http"),
        QStringLiteral("tcp"),
        QStringLiteral("tls"),
        QStringLiteral("ws"),
        QStringLiteral("wss"),
        QStringLiteral("dns"),
        QStringLiteral("smb"),
    });
    transForm->addRow(tr("目标传输协议:"), m_transportCombo);

    m_transportUrlEdit = new QLineEdit(transCard);
    m_transportUrlEdit->setObjectName(QStringLiteral("manageTransportUrlEdit"));
    m_transportUrlEdit->setPlaceholderText(tr("可选 C2 URL，如 https://host:443"));
    transForm->addRow(tr("目标 C2 地址:"), m_transportUrlEdit);
    transCardLayout->addLayout(transForm);

    auto* transBtnRow = new QHBoxLayout();
    m_transportBtn = new QPushButton(tr("下发协议迁移"), transCard);
    m_transportBtn->setObjectName(QStringLiteral("manageTransportBtn"));
    m_transportBtn->setProperty("variant", QStringLiteral("primary"));
    m_transportBtn->setFixedHeight(26);
    connect(m_transportBtn, &QPushButton::clicked, this, &BeaconManageWorkspace::migrateTransport);
    transBtnRow->addWidget(m_transportBtn);
    transBtnRow->addStretch(1);
    transCardLayout->addLayout(transBtnRow);
    grid->addWidget(transCard, 1, 1);

    grid->setRowStretch(2, 1);
    scroll->setWidget(content);
    return scroll;
}

QWidget* BeaconManageWorkspace::buildPersistenceTab(QWidget* parent) {
    auto* tab = new QWidget(parent);
    tab->setObjectName(QStringLiteral("managePersistenceTab"));
    tab->setProperty("surface", QStringLiteral("canvas"));

    auto* layout = new QVBoxLayout(tab);
    layout->setContentsMargins(8, 8, 8, 8);
    layout->setSpacing(8);

    auto* ctrlCard = new QFrame(tab);
    ctrlCard->setProperty("panel", QStringLiteral("surface"));
    auto* ctrlLayout = new QHBoxLayout(ctrlCard);
    ctrlLayout->setContentsMargins(10, 8, 10, 8);
    ctrlLayout->setSpacing(8);

    ctrlLayout->addWidget(new QLabel(tr("方式:"), ctrlCard));
    m_persistMethodCombo = new QComboBox(ctrlCard);
    m_persistMethodCombo->setObjectName(QStringLiteral("managePersistMethodCombo"));
    m_persistMethodCombo->addItems({
        QStringLiteral("registry"),
        QStringLiteral("scheduled_task"),
        QStringLiteral("startup_folder"),
        QStringLiteral("wmi"),
        QStringLiteral("service"),
        QStringLiteral("image_file"),
        QStringLiteral("com_hijack"),
        QStringLiteral("dll_search_order"),
        QStringLiteral("typelib"),
        QStringLiteral("logon_script"),
    });
    ctrlLayout->addWidget(m_persistMethodCombo);

    ctrlLayout->addWidget(new QLabel(tr("目标路径:"), ctrlCard));
    m_persistPathEdit = new QLineEdit(ctrlCard);
    m_persistPathEdit->setObjectName(QStringLiteral("managePersistPathEdit"));
    m_persistPathEdit->setPlaceholderText(tr("留空则使用当前植入体路径"));
    ctrlLayout->addWidget(m_persistPathEdit, 1);

    m_persistInstallBtn = new QPushButton(tr("安装持久化"), ctrlCard);
    m_persistInstallBtn->setObjectName(QStringLiteral("managePersistInstallBtn"));
    m_persistInstallBtn->setProperty("variant", QStringLiteral("primary"));
    m_persistInstallBtn->setFixedHeight(26);
    connect(m_persistInstallBtn, &QPushButton::clicked, this, &BeaconManageWorkspace::installPersistence);
    ctrlLayout->addWidget(m_persistInstallBtn);

    m_persistRemoveBtn = new QPushButton(tr("移除"), ctrlCard);
    m_persistRemoveBtn->setObjectName(QStringLiteral("managePersistRemoveBtn"));
    m_persistRemoveBtn->setFixedHeight(26);
    connect(m_persistRemoveBtn, &QPushButton::clicked, this, &BeaconManageWorkspace::removePersistence);
    ctrlLayout->addWidget(m_persistRemoveBtn);

    m_persistListBtn = new QPushButton(tr("枚举已安装"), ctrlCard);
    m_persistListBtn->setObjectName(QStringLiteral("managePersistListBtn"));
    m_persistListBtn->setFixedHeight(26);
    connect(m_persistListBtn, &QPushButton::clicked, this, &BeaconManageWorkspace::listPersistence);
    ctrlLayout->addWidget(m_persistListBtn);

    layout->addWidget(ctrlCard);

    m_persistOutput = new QPlainTextEdit(tab);
    m_persistOutput->setObjectName(QStringLiteral("managePersistOutput"));
    m_persistOutput->setReadOnly(true);
    m_persistOutput->setFont(theme::Tokens::monoFont(9.0));
    m_persistOutput->setPlaceholderText(tr("持久化任务状态与返回结果将显示在此处..."));
    layout->addWidget(m_persistOutput, 1);

    return tab;
}

QWidget* BeaconManageWorkspace::buildTokenTab(QWidget* parent) {
    auto* tab = new QWidget(parent);
    tab->setObjectName(QStringLiteral("manageTokenTab"));
    tab->setProperty("surface", QStringLiteral("canvas"));

    auto* layout = new QVBoxLayout(tab);
    layout->setContentsMargins(8, 8, 8, 8);
    layout->setSpacing(8);

    // Top action toolbar
    auto* topBar = new QFrame(tab);
    topBar->setProperty("panel", QStringLiteral("surface"));
    auto* topLayout = new QVBoxLayout(topBar);
    topLayout->setContentsMargins(10, 8, 10, 8);
    topLayout->setSpacing(6);

    auto* quickRow = new QHBoxLayout();
    m_tokenListProcsBtn = new QPushButton(tr("枚举进程 Token"), topBar);
    m_tokenListProcsBtn->setObjectName(QStringLiteral("manageTokenListProcsBtn"));
    m_tokenListProcsBtn->setFixedHeight(26);
    connect(m_tokenListProcsBtn, &QPushButton::clicked, this, &BeaconManageWorkspace::listProcessTokens);
    quickRow->addWidget(m_tokenListProcsBtn);

    m_tokenWhoamiBtn = new QPushButton(tr("Whoami"), topBar);
    m_tokenWhoamiBtn->setObjectName(QStringLiteral("manageTokenWhoamiBtn"));
    m_tokenWhoamiBtn->setFixedHeight(26);
    connect(m_tokenWhoamiBtn, &QPushButton::clicked, this, &BeaconManageWorkspace::queryWhoami);
    quickRow->addWidget(m_tokenWhoamiBtn);

    m_tokenRevertBtn = new QPushButton(tr("恢复原 Token (rev2self)"), topBar);
    m_tokenRevertBtn->setObjectName(QStringLiteral("manageTokenRevertBtn"));
    m_tokenRevertBtn->setFixedHeight(26);
    connect(m_tokenRevertBtn, &QPushButton::clicked, this, &BeaconManageWorkspace::revertToken);
    quickRow->addWidget(m_tokenRevertBtn);

    m_tokenRefreshBtn = new QPushButton(tr("刷新 Vault"), topBar);
    m_tokenRefreshBtn->setObjectName(QStringLiteral("manageTokenRefreshBtn"));
    m_tokenRefreshBtn->setFixedHeight(26);
    connect(m_tokenRefreshBtn, &QPushButton::clicked, this, &BeaconManageWorkspace::refreshTokens);
    quickRow->addWidget(m_tokenRefreshBtn);

    quickRow->addStretch(1);

    quickRow->addWidget(new QLabel(tr("窃取 PID:"), topBar));
    m_tokenStealPidSpin = new QSpinBox(topBar);
    m_tokenStealPidSpin->setObjectName(QStringLiteral("manageTokenStealPidSpin"));
    m_tokenStealPidSpin->setRange(1, 9999999);
    m_tokenStealPidSpin->setValue(4);
    quickRow->addWidget(m_tokenStealPidSpin);

    m_tokenStealBtn = new QPushButton(tr("窃取 Token"), topBar);
    m_tokenStealBtn->setObjectName(QStringLiteral("manageTokenStealBtn"));
    m_tokenStealBtn->setFixedHeight(26);
    connect(m_tokenStealBtn, &QPushButton::clicked, this, &BeaconManageWorkspace::stealToken);
    quickRow->addWidget(m_tokenStealBtn);
    topLayout->addLayout(quickRow);

    auto* makeRow = new QHBoxLayout();
    makeRow->addWidget(new QLabel(tr("Make Token 账号:"), topBar));
    m_tokenMakeUserEdit = new QLineEdit(topBar);
    m_tokenMakeUserEdit->setObjectName(QStringLiteral("manageTokenMakeUserEdit"));
    m_tokenMakeUserEdit->setPlaceholderText(QStringLiteral("DOMAIN\\username"));
    makeRow->addWidget(m_tokenMakeUserEdit, 1);

    makeRow->addWidget(new QLabel(tr("密码:"), topBar));
    m_tokenMakePassEdit = new QLineEdit(topBar);
    m_tokenMakePassEdit->setObjectName(QStringLiteral("manageTokenMakePassEdit"));
    m_tokenMakePassEdit->setEchoMode(QLineEdit::Password);
    m_tokenMakePassEdit->setPlaceholderText(tr("明文密码"));
    makeRow->addWidget(m_tokenMakePassEdit, 1);

    m_tokenLogonCombo = new QComboBox(topBar);
    m_tokenLogonCombo->setObjectName(QStringLiteral("manageTokenLogonCombo"));
    m_tokenLogonCombo->addItems({
        QStringLiteral("interactive"),
        QStringLiteral("network"),
        QStringLiteral("batch"),
        QStringLiteral("service"),
    });
    makeRow->addWidget(m_tokenLogonCombo);

    m_tokenMakeBtn = new QPushButton(tr("生成并模拟"), topBar);
    m_tokenMakeBtn->setObjectName(QStringLiteral("manageTokenMakeBtn"));
    m_tokenMakeBtn->setProperty("variant", QStringLiteral("primary"));
    m_tokenMakeBtn->setFixedHeight(26);
    connect(m_tokenMakeBtn, &QPushButton::clicked, this, &BeaconManageWorkspace::makeToken);
    makeRow->addWidget(m_tokenMakeBtn);
    topLayout->addLayout(makeRow);

    layout->addWidget(topBar);

    // Token Vault table
    m_tokenModel = new QStandardItemModel(this);
    m_tokenModel->setHorizontalHeaderLabels({
        tr("ID"),
        tr("PID"),
        tr("进程"),
        tr("用户"),
        tr("完整性"),
        tr("来源"),
        tr("状态"),
    });

    m_tokenTable = new QTableView(tab);
    m_tokenTable->setObjectName(QStringLiteral("manageTokenTable"));
    m_tokenTable->setModel(m_tokenModel);
    m_tokenTable->setSelectionBehavior(QAbstractItemView::SelectRows);
    m_tokenTable->setSelectionMode(QAbstractItemView::SingleSelection);
    m_tokenTable->setEditTriggers(QAbstractItemView::NoEditTriggers);
    m_tokenTable->setAlternatingRowColors(true);
    m_tokenTable->verticalHeader()->hide();
    m_tokenTable->horizontalHeader()->setStretchLastSection(true);
    m_tokenTable->setContextMenuPolicy(Qt::CustomContextMenu);
    connect(m_tokenTable, &QTableView::customContextMenuRequested,
            this, &BeaconManageWorkspace::onTokenContextMenuRequested);
    layout->addWidget(m_tokenTable, 2);

    auto* rowActionLayout = new QHBoxLayout();
    m_tokenImpersonateBtn = new QPushButton(tr("模拟选中 Token"), tab);
    m_tokenImpersonateBtn->setObjectName(QStringLiteral("manageTokenImpersonateBtn"));
    m_tokenImpersonateBtn->setFixedHeight(26);
    connect(m_tokenImpersonateBtn, &QPushButton::clicked, this, &BeaconManageWorkspace::impersonateSelectedToken);
    rowActionLayout->addWidget(m_tokenImpersonateBtn);

    m_tokenDropBtn = new QPushButton(tr("删除选中记录"), tab);
    m_tokenDropBtn->setObjectName(QStringLiteral("manageTokenDropBtn"));
    m_tokenDropBtn->setFixedHeight(26);
    connect(m_tokenDropBtn, &QPushButton::clicked, this, &BeaconManageWorkspace::dropSelectedToken);
    rowActionLayout->addWidget(m_tokenDropBtn);
    rowActionLayout->addStretch(1);
    layout->addLayout(rowActionLayout);

    m_tokenOutput = new QPlainTextEdit(tab);
    m_tokenOutput->setObjectName(QStringLiteral("manageTokenOutput"));
    m_tokenOutput->setReadOnly(true);
    m_tokenOutput->setMaximumHeight(110);
    m_tokenOutput->setFont(theme::Tokens::monoFont(8.5));
    m_tokenOutput->setPlaceholderText(tr("Token 命令输出日志..."));
    layout->addWidget(m_tokenOutput, 1);

    return tab;
}

QWidget* BeaconManageWorkspace::buildTrafficTab(QWidget* parent) {
    auto* tab = new QWidget(parent);
    tab->setObjectName(QStringLiteral("manageTrafficTab"));
    tab->setProperty("surface", QStringLiteral("canvas"));

    auto* layout = new QVBoxLayout(tab);
    layout->setContentsMargins(8, 8, 8, 8);
    layout->setSpacing(8);

    auto* statsBar = new QFrame(tab);
    statsBar->setProperty("panel", QStringLiteral("surface"));
    auto* statsLayout = new QHBoxLayout(statsBar);
    statsLayout->setContentsMargins(10, 8, 10, 8);
    statsLayout->setSpacing(14);

    m_totalTasksLabel = new QLabel(tr("任务总数: -"), statsBar);
    m_totalTasksLabel->setObjectName(QStringLiteral("manageTotalTasksLabel"));
    statsLayout->addWidget(m_totalTasksLabel);

    m_trafficSleepLabel = new QLabel(tr("Sleep: -"), statsBar);
    m_trafficSleepLabel->setObjectName(QStringLiteral("manageTrafficSleepLabel"));
    statsLayout->addWidget(m_trafficSleepLabel);

    m_trafficJitterLabel = new QLabel(tr("Jitter: -"), statsBar);
    m_trafficJitterLabel->setObjectName(QStringLiteral("manageTrafficJitterLabel"));
    statsLayout->addWidget(m_trafficJitterLabel);

    m_trafficLastSeenLabel = new QLabel(tr("最后在线: -"), statsBar);
    m_trafficLastSeenLabel->setObjectName(QStringLiteral("manageTrafficLastSeenLabel"));
    statsLayout->addWidget(m_trafficLastSeenLabel);

    statsLayout->addStretch(1);

    m_trafficKindCombo = new QComboBox(statsBar);
    m_trafficKindCombo->setObjectName(QStringLiteral("manageTrafficKindCombo"));
    m_trafficKindCombo->addItem(tr("全部事件"), QString());
    m_trafficKindCombo->addItem(tr("任务 (task)"), QStringLiteral("task"));
    m_trafficKindCombo->addItem(tr("截屏 (screenshot)"), QStringLiteral("screenshot"));
    m_trafficKindCombo->addItem(tr("凭据 (credential)"), QStringLiteral("credential"));
    m_trafficKindCombo->addItem(tr("状态 (status)"), QStringLiteral("status"));
    connect(m_trafficKindCombo, &QComboBox::currentIndexChanged, this, &BeaconManageWorkspace::refreshTimeline);
    statsLayout->addWidget(m_trafficKindCombo);

    m_trafficRefreshBtn = new QPushButton(tr("刷新"), statsBar);
    m_trafficRefreshBtn->setObjectName(QStringLiteral("manageTrafficRefreshBtn"));
    m_trafficRefreshBtn->setFixedHeight(26);
    connect(m_trafficRefreshBtn, &QPushButton::clicked, this, &BeaconManageWorkspace::refreshTimeline);
    statsLayout->addWidget(m_trafficRefreshBtn);

    layout->addWidget(statsBar);

    m_trafficModel = new QStandardItemModel(this);
    m_trafficModel->setHorizontalHeaderLabels({
        tr("时间"),
        tr("分类"),
        tr("类型"),
        tr("标题 / 命令"),
        tr("详情"),
        tr("状态"),
    });

    m_trafficTable = new QTableView(tab);
    m_trafficTable->setObjectName(QStringLiteral("manageTrafficTable"));
    m_trafficTable->setModel(m_trafficModel);
    m_trafficTable->setSelectionBehavior(QAbstractItemView::SelectRows);
    m_trafficTable->setEditTriggers(QAbstractItemView::NoEditTriggers);
    m_trafficTable->setAlternatingRowColors(true);
    m_trafficTable->verticalHeader()->hide();
    m_trafficTable->horizontalHeader()->setStretchLastSection(true);
    layout->addWidget(m_trafficTable, 1);

    return tab;
}

QString BeaconManageWorkspace::agentPath(const QString& suffix) const {
    const QString encodedId = QString::fromLatin1(QUrl::toPercentEncoding(m_beacon.id));
    return QStringLiteral("/agents/%1%2").arg(encodedId, suffix);
}

void BeaconManageWorkspace::updateHeaderAndTrafficMeta() {
    const QString host = m_beacon.hostname.isEmpty() ? m_beacon.id : m_beacon.hostname;
    if (m_headerLabel) {
        m_headerLabel->setText(tr("%1 (%2) · %3/%4 · %5")
                                   .arg(host,
                                        m_beacon.id,
                                        m_beacon.os.isEmpty() ? QStringLiteral("?") : m_beacon.os,
                                        m_beacon.arch.isEmpty() ? QStringLiteral("?") : m_beacon.arch,
                                        m_beacon.status.isEmpty() ? QStringLiteral("-") : m_beacon.status));
    }
    if (m_trafficSleepLabel) {
        m_trafficSleepLabel->setText(tr("Sleep: %1s").arg(m_beacon.sleepSec));
    }
    if (m_trafficJitterLabel) {
        m_trafficJitterLabel->setText(tr("Jitter: %1%").arg(m_beacon.jitterPct));
    }
    if (m_trafficLastSeenLabel) {
        m_trafficLastSeenLabel->setText(
            tr("最后在线: %1").arg(m_beacon.lastSeen.isEmpty() ? QStringLiteral("-") : m_beacon.lastSeen));
    }
}

void BeaconManageWorkspace::loadAgentConfig() {
    if (!m_api || m_beacon.id.isEmpty()) {
        return;
    }
    clearErrorBanner();

    QPointer<BeaconManageWorkspace> self(this);
    m_api->get(agentPath(QStringLiteral("/config")),
               [self](const QByteArray& body, int status, const QString& err) {
                   if (!self) {
                       return;
                   }
                   if (!err.isEmpty() || status >= 400) {
                       self->showErrorBanner(tr("读取 Beacon 配置失败: %1").arg(formatHttpError(status, err)));
                       return;
                   }
                   const QJsonObject data = unwrapDataObject(body);
                   const QJsonObject effective = data.value(QStringLiteral("effective")).toObject();
                   const int sleepVal = effective.value(QStringLiteral("sleep")).toInt();
                   const int jitterVal = effective.value(QStringLiteral("jitter")).toInt(-1);
                   if (sleepVal > 0 && self->m_sleepSpin) {
                       self->m_sleepSpin->setValue(sleepVal);
                   }
                   if (jitterVal >= 0 && self->m_jitterSpin) {
                       self->m_jitterSpin->setValue(std::clamp(jitterVal, 0, 100));
                   }
                   self->setStatusNotice(tr("已同步最新配置"));
               });
}

void BeaconManageWorkspace::applySleepJitter() {
    if (!m_api || m_beacon.id.isEmpty() || !m_sleepSpin || !m_jitterSpin) {
        return;
    }
    clearErrorBanner();
    const QJsonObject payload{
        {QStringLiteral("interval"), m_sleepSpin->value()},
        {QStringLiteral("jitter"), m_jitterSpin->value()},
    };

    QPointer<BeaconManageWorkspace> self(this);
    m_api->postJson(agentPath(QStringLiteral("/set_sleep")),
                    payload,
                    [self, interval = m_sleepSpin->value(), jitter = m_jitterSpin->value()](
                        const QByteArray&, int status, const QString& err) {
                        if (!self) {
                            return;
                        }
                        if (!err.isEmpty() || status >= 400) {
                            self->showErrorBanner(tr("设置 Sleep/Jitter 失败: %1").arg(formatHttpError(status, err)));
                            return;
                        }
                        self->m_beacon.sleepSec = interval;
                        self->m_beacon.jitterPct = jitter;
                        self->updateHeaderAndTrafficMeta();
                        self->setStatusNotice(tr("已下发 Sleep=%1s Jitter=%2%").arg(interval).arg(jitter));
                    });
}

void BeaconManageWorkspace::sendKeepAwake(int seconds) {
    if (!m_api || m_beacon.id.isEmpty()) {
        return;
    }
    clearErrorBanner();
    const QJsonObject payload{{QStringLiteral("seconds"), seconds}};

    QPointer<BeaconManageWorkspace> self(this);
    m_api->postJson(agentPath(QStringLiteral("/keep_awake")),
                    payload,
                    [self, seconds](const QByteArray&, int status, const QString& err) {
                        if (!self) {
                            return;
                        }
                        if (!err.isEmpty() || status >= 400) {
                            self->showErrorBanner(tr("Keep-Awake 请求失败: %1").arg(formatHttpError(status, err)));
                            return;
                        }
                        self->setStatusNotice(seconds == 0 ? tr("已下发释放 Keep-Awake")
                                                           : tr("已下发 Keep-Awake (%1s)").arg(seconds));
                    });
}

void BeaconManageWorkspace::setKillDate() {
    if (!m_api || m_beacon.id.isEmpty() || !m_killDateEdit) {
        return;
    }
    clearErrorBanner();
    const QString dateStr = m_killDateEdit->date().toString(QStringLiteral("yyyy-MM-dd"));
    const QJsonObject payload{{QStringLiteral("kill_date"), dateStr}};

    QPointer<BeaconManageWorkspace> self(this);
    m_api->postJson(agentPath(QStringLiteral("/kill_date")),
                    payload,
                    [self, dateStr](const QByteArray&, int status, const QString& err) {
                        if (!self) {
                            return;
                        }
                        if (!err.isEmpty() || status >= 400) {
                            self->showErrorBanner(tr("设置 Kill Date 失败: %1").arg(formatHttpError(status, err)));
                            return;
                        }
                        self->setStatusNotice(tr("已设置 Kill Date: %1").arg(dateStr));
                    });
}

void BeaconManageWorkspace::clearKillDate() {
    if (!m_api || m_beacon.id.isEmpty()) {
        return;
    }
    clearErrorBanner();

    QPointer<BeaconManageWorkspace> self(this);
    m_api->deleteReq(agentPath(QStringLiteral("/kill_date")),
                     [self](const QByteArray&, int status, const QString& err) {
                         if (!self) {
                             return;
                         }
                         if (!err.isEmpty() || status >= 400) {
                             self->showErrorBanner(tr("清除 Kill Date 失败: %1").arg(formatHttpError(status, err)));
                             return;
                         }
                         self->setStatusNotice(tr("已清除 Kill Date"));
                     });
}

void BeaconManageWorkspace::migrateTransport() {
    if (!m_api || m_beacon.id.isEmpty() || !m_transportCombo) {
        return;
    }
    clearErrorBanner();

    const QString transport = m_transportCombo->currentText().trimmed();
    const QString c2Url = m_transportUrlEdit ? m_transportUrlEdit->text().trimmed() : QString();
    QJsonObject payload{{QStringLiteral("transport"), transport}};
    if (!c2Url.isEmpty()) {
        payload.insert(QStringLiteral("c2_url"), c2Url);
    }

    QPointer<BeaconManageWorkspace> self(this);
    m_api->postJson(agentPath(QStringLiteral("/transport")),
                    payload,
                    [self, transport](const QByteArray&, int status, const QString& err) {
                        if (!self) {
                            return;
                        }
                        if (!err.isEmpty() || status >= 400) {
                            self->showErrorBanner(tr("下发协议迁移失败: %1").arg(formatHttpError(status, err)));
                            return;
                        }
                        self->setStatusNotice(tr("已排队协议迁移: %1").arg(transport));
                    });
}

void BeaconManageWorkspace::sendPersistenceAction(const QString& action) {
    if (!m_api || m_beacon.id.isEmpty()) {
        return;
    }
    clearErrorBanner();

    const QString method = m_persistMethodCombo ? m_persistMethodCombo->currentText().trimmed() : QString();
    const QString binPath = m_persistPathEdit ? m_persistPathEdit->text().trimmed() : QString();
    QList<QPair<QString, QString>> form{{QStringLiteral("action"), action}};
    if (action != QLatin1String("list")) {
        form.append({QStringLiteral("method"), method});
        if (!binPath.isEmpty()) {
            form.append({QStringLiteral("binary_path"), binPath});
        }
    }

    QPointer<BeaconManageWorkspace> self(this);
    m_api->postRaw(agentPath(QStringLiteral("/persistence")),
                   encodeFormUrlParams(form),
                   QStringLiteral("application/x-www-form-urlencoded"),
                   [self, action, method](const QByteArray&, int status, const QString& err) {
                       if (!self) {
                           return;
                       }
                       if (!err.isEmpty() || status >= 400) {
                           self->showErrorBanner(tr("持久化请求失败: %1").arg(formatHttpError(status, err)));
                           return;
                       }
                       if (self->m_persistOutput) {
                           self->m_persistOutput->appendPlainText(
                               tr("[已排队] action=%1 method=%2").arg(action, method));
                       }
                       self->setStatusNotice(tr("已下发持久化任务 (%1)").arg(action));
                   });
}

void BeaconManageWorkspace::installPersistence() {
    sendPersistenceAction(QStringLiteral("add"));
}

void BeaconManageWorkspace::removePersistence() {
    sendPersistenceAction(QStringLiteral("remove"));
}

void BeaconManageWorkspace::listPersistence() {
    sendPersistenceAction(QStringLiteral("list"));
}

void BeaconManageWorkspace::refreshTokens() {
    if (!m_api || m_beacon.id.isEmpty() || !m_tokenModel) {
        return;
    }
    clearErrorBanner();

    QPointer<BeaconManageWorkspace> self(this);
    m_api->get(agentPath(QStringLiteral("/token/list")),
               [self](const QByteArray& body, int status, const QString& err) {
                   if (!self || !self->m_tokenModel) {
                       return;
                   }
                   if (!err.isEmpty() || status >= 400) {
                       self->showErrorBanner(tr("获取 Token 列表失败: %1").arg(formatHttpError(status, err)));
                       return;
                   }
                   self->m_tokenModel->removeRows(0, self->m_tokenModel->rowCount());
                   const QJsonArray arr = unwrapDataArray(body);
                   for (const QJsonValue& val : arr) {
                       if (!val.isObject()) {
                           continue;
                       }
                       const QJsonObject o = val.toObject();
                       const int id = o.value(QStringLiteral("id")).toInt();
                       const int pid = o.value(QStringLiteral("pid")).toInt();
                       const QString proc = o.value(QStringLiteral("process_name")).toString();
                       const QString domain = o.value(QStringLiteral("domain")).toString();
                       const QString user = o.value(QStringLiteral("username")).toString();
                       const QString fullUser = domain.isEmpty() ? user : QStringLiteral("%1\\%2").arg(domain, user);
                       const QString integrity = o.value(QStringLiteral("integrity")).toString();
                       const QString source = o.value(QStringLiteral("source")).toString();
                       const bool active = o.value(QStringLiteral("active")).toBool();

                       auto* idItem = new QStandardItem(QString::number(id));
                       idItem->setData(id, kTokenIdRole);
                       idItem->setFont(theme::Tokens::monoFont(9.0));
                       auto* pidItem = new QStandardItem(QString::number(pid));
                       pidItem->setFont(theme::Tokens::monoFont(9.0));
                       auto* procItem = new QStandardItem(proc.isEmpty() ? QStringLiteral("-") : proc);
                       auto* userItem = new QStandardItem(fullUser.isEmpty() ? QStringLiteral("-") : fullUser);
                       auto* intItem = new QStandardItem(integrity.isEmpty() ? QStringLiteral("-") : integrity);
                       auto* srcItem = new QStandardItem(source.isEmpty() ? QStringLiteral("-") : source);
                       auto* actItem = new QStandardItem(active ? tr("活动中") : tr("已保存"));

                       QList<QStandardItem*> row{idItem, pidItem, procItem, userItem, intItem, srcItem, actItem};
                       for (QStandardItem* it : row) {
                           it->setEditable(false);
                       }
                       self->m_tokenModel->appendRow(row);
                   }
               });
}

void BeaconManageWorkspace::listProcessTokens() {
    if (!m_api || m_beacon.id.isEmpty()) {
        return;
    }
    clearErrorBanner();
    QPointer<BeaconManageWorkspace> self(this);
    m_api->postJson(agentPath(QStringLiteral("/token/list_procs")),
                    QJsonObject{},
                    [self](const QByteArray&, int status, const QString& err) {
                        if (!self) {
                            return;
                        }
                        if (!err.isEmpty() || status >= 400) {
                            self->showErrorBanner(tr("枚举进程 Token 失败: %1").arg(formatHttpError(status, err)));
                            return;
                        }
                        self->setStatusNotice(tr("已排队 token_list_procs"));
                    });
}

void BeaconManageWorkspace::queryWhoami() {
    if (!m_api || m_beacon.id.isEmpty()) {
        return;
    }
    clearErrorBanner();
    QPointer<BeaconManageWorkspace> self(this);
    m_api->postJson(agentPath(QStringLiteral("/token/whoami")),
                    QJsonObject{},
                    [self](const QByteArray&, int status, const QString& err) {
                        if (!self) {
                            return;
                        }
                        if (!err.isEmpty() || status >= 400) {
                            self->showErrorBanner(tr("查询 Whoami 失败: %1").arg(formatHttpError(status, err)));
                            return;
                        }
                        self->setStatusNotice(tr("已排队 token_whoami"));
                    });
}

void BeaconManageWorkspace::revertToken() {
    if (!m_api || m_beacon.id.isEmpty()) {
        return;
    }
    clearErrorBanner();
    QPointer<BeaconManageWorkspace> self(this);
    m_api->postJson(agentPath(QStringLiteral("/token/revert")),
                    QJsonObject{},
                    [self](const QByteArray&, int status, const QString& err) {
                        if (!self) {
                            return;
                        }
                        if (!err.isEmpty() || status >= 400) {
                            self->showErrorBanner(tr("rev2self 失败: %1").arg(formatHttpError(status, err)));
                            return;
                        }
                        self->setStatusNotice(tr("已排队 rev2self"));
                        self->refreshTokens();
                    });
}

void BeaconManageWorkspace::makeToken() {
    if (!m_api || m_beacon.id.isEmpty() || !m_tokenMakeUserEdit) {
        return;
    }
    const QString user = m_tokenMakeUserEdit->text().trimmed();
    if (user.isEmpty()) {
        showErrorBanner(tr("请填写 DOMAIN\\user 或 user@domain。"));
        return;
    }
    clearErrorBanner();
    const QString password = m_tokenMakePassEdit ? m_tokenMakePassEdit->text() : QString();
    const QString logonType = m_tokenLogonCombo ? m_tokenLogonCombo->currentText() : QStringLiteral("interactive");

    const QList<QPair<QString, QString>> form{
        {QStringLiteral("user"), user},
        {QStringLiteral("password"), password},
        {QStringLiteral("logon_type"), logonType},
    };

    QPointer<BeaconManageWorkspace> self(this);
    m_api->postRaw(agentPath(QStringLiteral("/token/make")),
                   encodeFormUrlParams(form),
                   QStringLiteral("application/x-www-form-urlencoded"),
                   [self, user](const QByteArray&, int status, const QString& err) {
                       if (!self) {
                           return;
                       }
                       if (!err.isEmpty() || status >= 400) {
                           self->showErrorBanner(tr("Make Token 失败: %1").arg(formatHttpError(status, err)));
                           return;
                       }
                       if (self->m_tokenMakePassEdit) {
                           self->m_tokenMakePassEdit->clear();
                       }
                       self->setStatusNotice(tr("已排队 make_token: %1").arg(user));
                   });
}

void BeaconManageWorkspace::stealToken() {
    if (!m_api || m_beacon.id.isEmpty() || !m_tokenStealPidSpin) {
        return;
    }
    clearErrorBanner();
    const QString pidStr = QString::number(m_tokenStealPidSpin->value());
    const QList<QPair<QString, QString>> form{{QStringLiteral("pid"), pidStr}};

    QPointer<BeaconManageWorkspace> self(this);
    m_api->postRaw(agentPath(QStringLiteral("/token/steal")),
                   encodeFormUrlParams(form),
                   QStringLiteral("application/x-www-form-urlencoded"),
                   [self, pidStr](const QByteArray&, int status, const QString& err) {
                       if (!self) {
                           return;
                        }
                       if (!err.isEmpty() || status >= 400) {
                           self->showErrorBanner(tr("窃取 Token 失败: %1").arg(formatHttpError(status, err)));
                           return;
                       }
                       self->setStatusNotice(tr("已排队 token_steal PID %1").arg(pidStr));
                   });
}

int BeaconManageWorkspace::selectedTokenId() const {
    if (!m_tokenTable || !m_tokenTable->selectionModel()) {
        return 0;
    }
    const QModelIndexList rows = m_tokenTable->selectionModel()->selectedRows();
    if (rows.isEmpty()) {
        return 0;
    }
    return rows.first().siblingAtColumn(0).data(kTokenIdRole).toInt();
}

void BeaconManageWorkspace::impersonateSelectedToken() {
    const int tokenId = selectedTokenId();
    if (tokenId <= 0 || !m_api || m_beacon.id.isEmpty()) {
        return;
    }
    clearErrorBanner();

    QPointer<BeaconManageWorkspace> self(this);
    m_api->postJson(agentPath(QStringLiteral("/token/%1/impersonate").arg(tokenId)),
                    QJsonObject{},
                    [self, tokenId](const QByteArray&, int status, const QString& err) {
                        if (!self) {
                            return;
                        }
                        if (!err.isEmpty() || status >= 400) {
                            self->showErrorBanner(tr("模拟 Token 失败: %1").arg(formatHttpError(status, err)));
                            return;
                        }
                        self->setStatusNotice(tr("已排队模拟 Token #%1").arg(tokenId));
                    });
}

void BeaconManageWorkspace::dropSelectedToken() {
    const int tokenId = selectedTokenId();
    if (tokenId <= 0 || !m_api || m_beacon.id.isEmpty()) {
        return;
    }
    clearErrorBanner();

    QPointer<BeaconManageWorkspace> self(this);
    m_api->deleteReq(agentPath(QStringLiteral("/token/%1").arg(tokenId)),
                     [self](const QByteArray&, int status, const QString& err) {
                         if (!self) {
                             return;
                         }
                         if (!err.isEmpty() || status >= 400) {
                             self->showErrorBanner(tr("删除 Token 失败: %1").arg(formatHttpError(status, err)));
                             return;
                         }
                         self->refreshTokens();
                     });
}

void BeaconManageWorkspace::onTokenContextMenuRequested(const QPoint& pos) {
    if (!m_tokenTable || selectedTokenId() <= 0) {
        return;
    }
    QMenu menu(this);
    QAction* impAct = menu.addAction(tr("模拟此 Token"));
    QAction* dropAct = menu.addAction(tr("从 Vault 删除"));
    QAction* chosen = menu.exec(m_tokenTable->viewport()->mapToGlobal(pos));
    if (chosen == impAct) {
        impersonateSelectedToken();
    } else if (chosen == dropAct) {
        dropSelectedToken();
    }
}

void BeaconManageWorkspace::refreshTimeline() {
    if (!m_api || m_beacon.id.isEmpty() || !m_trafficModel) {
        return;
    }
    clearErrorBanner();

    const QString encodedId = QString::fromLatin1(QUrl::toPercentEncoding(m_beacon.id));
    QString path = QStringLiteral("/api/agents/%1/timeline?limit=200").arg(encodedId);
    const QString kind = m_trafficKindCombo ? m_trafficKindCombo->currentData().toString() : QString();
    if (!kind.isEmpty()) {
        path += QStringLiteral("&kinds=%1").arg(kind);
    }

    QPointer<BeaconManageWorkspace> self(this);
    m_api->get(path, [self](const QByteArray& body, int status, const QString& err) {
        if (!self || !self->m_trafficModel) {
            return;
        }
        if (!err.isEmpty() || status >= 400) {
            self->showErrorBanner(tr("加载 Beacon 时间线失败: %1").arg(formatHttpError(status, err)));
            return;
        }

        const QJsonObject data = unwrapDataObject(body);
        if (self->m_totalTasksLabel) {
            const qint64 total = data.value(QStringLiteral("total")).toInteger();
            self->m_totalTasksLabel->setText(tr("任务总数: %1").arg(total));
        }

        self->m_trafficModel->removeRows(0, self->m_trafficModel->rowCount());
        const QJsonArray events = data.value(QStringLiteral("events")).toArray();
        for (const QJsonValue& val : events) {
            if (!val.isObject()) {
                continue;
            }
            const QJsonObject ev = val.toObject();
            auto* timeItem = new QStandardItem(ev.value(QStringLiteral("time")).toString());
            timeItem->setFont(theme::Tokens::monoFont(8.5));
            auto* kindItem = new QStandardItem(ev.value(QStringLiteral("kind")).toString());
            auto* typeItem = new QStandardItem(ev.value(QStringLiteral("type")).toString());
            auto* titleItem = new QStandardItem(ev.value(QStringLiteral("title")).toString());
            auto* detailItem = new QStandardItem(ev.value(QStringLiteral("detail")).toString());
            auto* statusItem = new QStandardItem(ev.value(QStringLiteral("status")).toString());

            QList<QStandardItem*> row{timeItem, kindItem, typeItem, titleItem, detailItem, statusItem};
            for (QStandardItem* it : row) {
                it->setEditable(false);
            }
            self->m_trafficModel->appendRow(row);
        }
    });
}

void BeaconManageWorkspace::onTaskUpdated(const core::Task& task) {
    if (task.beaconId != m_beacon.id) {
        return;
    }
    if (task.type.startsWith(QLatin1String("persistence"))) {
        if (m_persistOutput && !task.output.isEmpty()) {
            m_persistOutput->appendPlainText(QStringLiteral("[%1] %2\n%3")
                                                 .arg(task.type, task.status, task.output));
        }
        return;
    }
    if (task.type.startsWith(QLatin1String("token_"))) {
        if (m_tokenOutput && !task.output.isEmpty()) {
            m_tokenOutput->appendPlainText(QStringLiteral("[%1] %2\n%3")
                                               .arg(task.type, task.status, task.output));
        }
        if (task.type == QLatin1String("token_steal") ||
            task.type == QLatin1String("token_make") ||
            task.type == QLatin1String("token_revert")) {
            refreshTokens();
        }
    }
}

void BeaconManageWorkspace::onBeaconUpserted(const core::Beacon& beacon) {
    if (beacon.id != m_beacon.id) {
        return;
    }
    m_beacon = beacon;
    updateHeaderAndTrafficMeta();
}

void BeaconManageWorkspace::showErrorBanner(const QString& message) {
    if (m_errorLabel && m_errorBanner) {
        m_errorLabel->setText(message);
        m_errorBanner->show();
    }
}

void BeaconManageWorkspace::clearErrorBanner() {
    if (m_errorBanner) {
        m_errorBanner->hide();
    }
    if (m_errorLabel) {
        m_errorLabel->clear();
    }
}

void BeaconManageWorkspace::setStatusNotice(const QString& message) {
    if (m_statusLabel) {
        m_statusLabel->setText(message);
    }
}

} // namespace sovereign::ui
