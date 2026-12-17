#include "ui/views/beacon_inspector_drawer.h"

#include "net/transport_iface.h"
#include "ui/theme/pill_delegate.h"
#include "ui/theme/svg_icon_provider.h"
#include "ui/theme/theme_tokens.h"

#include <QFormLayout>
#include <QFrame>
#include <QGridLayout>
#include <QHBoxLayout>
#include <QJsonObject>
#include <QLabel>
#include <QLineEdit>
#include <QPointer>
#include <QPushButton>
#include <QScrollArea>
#include <QSignalBlocker>
#include <QSpinBox>
#include <QVBoxLayout>

namespace sovereign::ui {
namespace {

QLabel* makeMetaValueLabel(QWidget* parent) {
    auto* lbl = new QLabel(QStringLiteral("-"), parent);
    lbl->setTextInteractionFlags(Qt::TextSelectableByMouse);
    lbl->setWordWrap(true);
    return lbl;
}

QLabel* makeMetaKeyLabel(const QString& text, QWidget* parent) {
    auto* lbl = new QLabel(text, parent);
    lbl->setProperty("role", QStringLiteral("muted"));
    return lbl;
}

theme::PillKind pillKindForStatus(const QString& status) {
    if (status.compare(QStringLiteral("online"), Qt::CaseInsensitive) == 0) {
        return theme::PillKind::Online;
    }
    if (status.compare(QStringLiteral("sleep"), Qt::CaseInsensitive) == 0) {
        return theme::PillKind::Sleep;
    }
    return theme::PillKind::Offline;
}

QString labelForStatus(const QString& status) {
    if (status.compare(QStringLiteral("online"), Qt::CaseInsensitive) == 0) {
        return BeaconInspectorDrawer::tr("在线");
    }
    if (status.compare(QStringLiteral("sleep"), Qt::CaseInsensitive) == 0) {
        return BeaconInspectorDrawer::tr("休眠");
    }
    return BeaconInspectorDrawer::tr("离线");
}

} // namespace

BeaconInspectorDrawer::BeaconInspectorDrawer(net::TransportIface* api, QWidget* parent)
    : QWidget(parent),
      m_api(api) {
    setMinimumWidth(280);
    setProperty("surface", QStringLiteral("canvas"));
    setupUi();
    clear();
}

void BeaconInspectorDrawer::setupUi() {
    auto* outerLayout = new QVBoxLayout(this);
    outerLayout->setContentsMargins(0, 0, 0, 0);
    outerLayout->setSpacing(0);

    auto* scrollArea = new QScrollArea(this);
    scrollArea->setWidgetResizable(true);
    scrollArea->setFrameShape(QFrame::NoFrame);

    auto* content = new QWidget(scrollArea);
    content->setProperty("surface", QStringLiteral("canvas"));
    auto* mainLayout = new QVBoxLayout(content);
    mainLayout->setContentsMargins(12, 12, 12, 12);
    mainLayout->setSpacing(10);

    // Header card
    auto* headerCard = new QFrame(content);
    headerCard->setProperty("panel", QStringLiteral("surface"));
    auto* headerLayout = new QHBoxLayout(headerCard);
    headerLayout->setContentsMargins(12, 10, 12, 10);
    headerLayout->setSpacing(8);

    m_titleLabel = new QLabel(tr("未选择会话"), headerCard);
    QFont titleFont = theme::Tokens::uiFont(11.0);
    titleFont.setWeight(QFont::DemiBold);
    m_titleLabel->setFont(titleFont);
    m_titleLabel->setWordWrap(true);
    headerLayout->addWidget(m_titleLabel, 1);

    m_statusPill = new QLabel(tr("离线"), headerCard);
    m_statusPill->setAlignment(Qt::AlignCenter);
    m_statusPill->setFixedHeight(22);
    headerLayout->addWidget(m_statusPill);
    mainLayout->addWidget(headerCard);

    // Quick actions card
    auto* actionsCard = new QFrame(content);
    actionsCard->setProperty("panel", QStringLiteral("surface"));
    auto* actionsLayout = new QVBoxLayout(actionsCard);
    actionsLayout->setContentsMargins(12, 10, 12, 10);
    actionsLayout->setSpacing(8);

    auto* actionsTitle = new QLabel(tr("快捷工作区"), actionsCard);
    actionsTitle->setProperty("role", QStringLiteral("secondary"));
    actionsLayout->addWidget(actionsTitle);

    auto* actionsGrid = new QGridLayout();
    actionsGrid->setSpacing(6);

    m_terminalBtn = new QPushButton(
        theme::svgIcon(QStringLiteral("terminal"), theme::Tokens::accent, 15),
        tr("交互终端"),
        actionsCard);
    m_terminalBtn->setObjectName(QStringLiteral("openTerminalBtn"));
    m_terminalBtn->setProperty("variant", QStringLiteral("primary"));

    m_filesBtn = new QPushButton(
        theme::svgIcon(QStringLiteral("folder"), theme::Tokens::textSecondary, 15),
        tr("文件浏览"),
        actionsCard);
    m_filesBtn->setObjectName(QStringLiteral("openFilesBtn"));

    m_processBtn = new QPushButton(
        theme::svgIcon(QStringLiteral("ops"), theme::Tokens::textSecondary, 15),
        tr("进程树"),
        actionsCard);
    m_processBtn->setObjectName(QStringLiteral("openProcessBtn"));

    m_screenBtn = new QPushButton(
        theme::svgIcon(QStringLiteral("screen"), theme::Tokens::textSecondary, 15),
        tr("屏幕监控"),
        actionsCard);
    m_screenBtn->setObjectName(QStringLiteral("openScreenBtn"));

    m_manageBtn = new QPushButton(
        theme::svgIcon(QStringLiteral("settings"), theme::Tokens::textSecondary, 15),
        tr("配置 / 持久化 / Token"),
        actionsCard);
    m_manageBtn->setObjectName(QStringLiteral("openManageBtn"));

    actionsGrid->addWidget(m_terminalBtn, 0, 0);
    actionsGrid->addWidget(m_filesBtn, 0, 1);
    actionsGrid->addWidget(m_processBtn, 1, 0);
    actionsGrid->addWidget(m_screenBtn, 1, 1);
    actionsGrid->addWidget(m_manageBtn, 2, 0, 1, 2);
    actionsLayout->addLayout(actionsGrid);
    mainLayout->addWidget(actionsCard);

    connect(m_terminalBtn, &QPushButton::clicked, this, [this]() {
        if (!m_beacon.id.isEmpty()) emit openTerminalRequested(m_beacon.id);
    });
    connect(m_filesBtn, &QPushButton::clicked, this, [this]() {
        if (!m_beacon.id.isEmpty()) emit openFilesRequested(m_beacon.id);
    });
    connect(m_processBtn, &QPushButton::clicked, this, [this]() {
        if (!m_beacon.id.isEmpty()) emit openProcessRequested(m_beacon.id);
    });
    connect(m_screenBtn, &QPushButton::clicked, this, [this]() {
        if (!m_beacon.id.isEmpty()) emit openScreenRequested(m_beacon.id);
    });
    connect(m_manageBtn, &QPushButton::clicked, this, [this]() {
        if (!m_beacon.id.isEmpty()) emit openManageRequested(m_beacon.id);
    });

    // Metadata card
    auto* metaCard = new QFrame(content);
    metaCard->setProperty("panel", QStringLiteral("surface"));
    auto* metaForm = new QFormLayout(metaCard);
    metaForm->setContentsMargins(12, 10, 12, 10);
    metaForm->setSpacing(6);
    metaForm->setLabelAlignment(Qt::AlignLeft | Qt::AlignVCenter);

    m_idValue = makeMetaValueLabel(metaCard);
    m_idValue->setFont(theme::Tokens::monoFont(8.5));
    m_osArchValue = makeMetaValueLabel(metaCard);
    m_internalIpValue = makeMetaValueLabel(metaCard);
    m_internalIpValue->setFont(theme::Tokens::monoFont(9.0));
    m_externalIpValue = makeMetaValueLabel(metaCard);
    m_externalIpValue->setFont(theme::Tokens::monoFont(9.0));
    m_userValue = makeMetaValueLabel(metaCard);
    m_processValue = makeMetaValueLabel(metaCard);
    m_listenerValue = makeMetaValueLabel(metaCard);
    m_parentValue = makeMetaValueLabel(metaCard);
    m_lastSeenValue = makeMetaValueLabel(metaCard);
    m_tagsValue = makeMetaValueLabel(metaCard);

    metaForm->addRow(makeMetaKeyLabel(tr("ID"), metaCard), m_idValue);
    metaForm->addRow(makeMetaKeyLabel(tr("系统"), metaCard), m_osArchValue);
    metaForm->addRow(makeMetaKeyLabel(tr("内网 IP"), metaCard), m_internalIpValue);
    metaForm->addRow(makeMetaKeyLabel(tr("外网 IP"), metaCard), m_externalIpValue);
    metaForm->addRow(makeMetaKeyLabel(tr("用户 / 权限"), metaCard), m_userValue);
    metaForm->addRow(makeMetaKeyLabel(tr("进程"), metaCard), m_processValue);
    metaForm->addRow(makeMetaKeyLabel(tr("监听器"), metaCard), m_listenerValue);
    metaForm->addRow(makeMetaKeyLabel(tr("父节点"), metaCard), m_parentValue);
    metaForm->addRow(makeMetaKeyLabel(tr("最近回连"), metaCard), m_lastSeenValue);
    metaForm->addRow(makeMetaKeyLabel(tr("标签"), metaCard), m_tagsValue);
    mainLayout->addWidget(metaCard);

    // Inline Sleep / Jitter editor card
    auto* sleepCard = new QFrame(content);
    sleepCard->setProperty("panel", QStringLiteral("surface"));
    auto* sleepLayout = new QVBoxLayout(sleepCard);
    sleepLayout->setContentsMargins(12, 10, 12, 10);
    sleepLayout->setSpacing(8);

    auto* sleepTitle = new QLabel(tr("回连间隔 (Sleep / Jitter)"), sleepCard);
    sleepTitle->setProperty("role", QStringLiteral("secondary"));
    sleepLayout->addWidget(sleepTitle);

    auto* sleepInputs = new QHBoxLayout();
    sleepInputs->setSpacing(6);

    m_sleepSpin = new QSpinBox(sleepCard);
    m_sleepSpin->setObjectName(QStringLiteral("sleepSecSpin"));
    m_sleepSpin->setRange(1, 86400);
    m_sleepSpin->setSuffix(QStringLiteral(" s"));

    m_jitterSpin = new QSpinBox(sleepCard);
    m_jitterSpin->setObjectName(QStringLiteral("jitterPctSpin"));
    m_jitterSpin->setRange(0, 100);
    m_jitterSpin->setSuffix(QStringLiteral(" %"));

    m_saveSleepBtn = new QPushButton(tr("保存"), sleepCard);
    m_saveSleepBtn->setObjectName(QStringLiteral("saveSleepBtn"));

    sleepInputs->addWidget(m_sleepSpin, 1);
    sleepInputs->addWidget(m_jitterSpin, 1);
    sleepInputs->addWidget(m_saveSleepBtn);
    sleepLayout->addLayout(sleepInputs);
    mainLayout->addWidget(sleepCard);

    connect(m_sleepSpin, &QSpinBox::valueChanged, this, [this](int) { m_sleepDirty = true; });
    connect(m_jitterSpin, &QSpinBox::valueChanged, this, [this](int) { m_sleepDirty = true; });
    connect(m_saveSleepBtn, &QPushButton::clicked, this, &BeaconInspectorDrawer::onSaveSleepClicked);

    // Inline Note editor card
    auto* noteCard = new QFrame(content);
    noteCard->setProperty("panel", QStringLiteral("surface"));
    auto* noteLayout = new QVBoxLayout(noteCard);
    noteLayout->setContentsMargins(12, 10, 12, 10);
    noteLayout->setSpacing(8);

    auto* noteTitle = new QLabel(tr("备注"), noteCard);
    noteTitle->setProperty("role", QStringLiteral("secondary"));
    noteLayout->addWidget(noteTitle);

    auto* noteRow = new QHBoxLayout();
    noteRow->setSpacing(6);
    m_noteEdit = new QLineEdit(noteCard);
    m_noteEdit->setObjectName(QStringLiteral("noteEdit"));
    m_noteEdit->setPlaceholderText(tr("输入备注信息..."));

    m_saveNoteBtn = new QPushButton(tr("保存"), noteCard);
    m_saveNoteBtn->setObjectName(QStringLiteral("saveNoteBtn"));

    noteRow->addWidget(m_noteEdit, 1);
    noteRow->addWidget(m_saveNoteBtn);
    noteLayout->addLayout(noteRow);
    mainLayout->addWidget(noteCard);

    connect(m_noteEdit, &QLineEdit::textEdited, this, [this](const QString&) { m_noteDirty = true; });
    connect(m_saveNoteBtn, &QPushButton::clicked, this, &BeaconInspectorDrawer::onSaveNoteClicked);

    m_feedbackLabel = new QLabel(content);
    m_feedbackLabel->setWordWrap(true);
    m_feedbackLabel->hide();
    mainLayout->addWidget(m_feedbackLabel);

    mainLayout->addStretch(1);

    scrollArea->setWidget(content);
    outerLayout->addWidget(scrollArea);
}

void BeaconInspectorDrawer::setBeacon(const core::Beacon& beacon) {
    m_beacon = beacon;
    m_sleepDirty = false;
    m_noteDirty = false;
    setFeedback(QString());
    refreshFields(true);
}

void BeaconInspectorDrawer::refreshBeacon(const core::Beacon& beacon) {
    if (m_beacon.id.isEmpty() || m_beacon.id != beacon.id) {
        setBeacon(beacon);
        return;
    }
    m_beacon = beacon;
    refreshFields(false);
}

void BeaconInspectorDrawer::clear() {
    m_beacon = core::Beacon{};
    m_sleepDirty = false;
    m_noteDirty = false;
    setFeedback(QString());
    refreshFields(true);
}

void BeaconInspectorDrawer::refreshFields(bool resetEditors) {
    const bool active = !m_beacon.id.isEmpty();

    m_terminalBtn->setEnabled(active);
    m_filesBtn->setEnabled(active);
    m_processBtn->setEnabled(active);
    m_screenBtn->setEnabled(active);
    m_manageBtn->setEnabled(active);
    m_sleepSpin->setEnabled(active);
    m_jitterSpin->setEnabled(active);
    m_saveSleepBtn->setEnabled(active);
    m_noteEdit->setEnabled(active);
    m_saveNoteBtn->setEnabled(active);

    if (!active) {
        m_titleLabel->setText(tr("未选择会话"));
        const theme::PillStyle ps = theme::pillStyle(theme::PillKind::Offline);
        m_statusPill->setText(tr("离线"));
        m_statusPill->setStyleSheet(
            QStringLiteral("background-color: %1; color: %2; border-radius: 4px; padding: 2px 8px; font-weight: 600;")
                .arg(ps.bg.name(), ps.fg.name()));
        m_idValue->setText(QStringLiteral("-"));
        m_osArchValue->setText(QStringLiteral("-"));
        m_internalIpValue->setText(QStringLiteral("-"));
        m_externalIpValue->setText(QStringLiteral("-"));
        m_userValue->setText(QStringLiteral("-"));
        m_processValue->setText(QStringLiteral("-"));
        m_listenerValue->setText(QStringLiteral("-"));
        m_parentValue->setText(QStringLiteral("-"));
        m_lastSeenValue->setText(QStringLiteral("-"));
        m_tagsValue->setText(QStringLiteral("-"));
        m_sleepSpin->setValue(5);
        m_jitterSpin->setValue(0);
        m_noteEdit->clear();
        return;
    }

    m_titleLabel->setText(m_beacon.hostname.isEmpty() ? m_beacon.id : m_beacon.hostname);
    const theme::PillStyle ps = theme::pillStyle(pillKindForStatus(m_beacon.status));
    m_statusPill->setText(labelForStatus(m_beacon.status));
    m_statusPill->setStyleSheet(
        QStringLiteral("background-color: %1; color: %2; border-radius: 4px; padding: 2px 8px; font-weight: 600;")
            .arg(ps.bg.name(), ps.fg.name()));

    m_idValue->setText(m_beacon.id);
    const QString osArch = (!m_beacon.os.isEmpty() && !m_beacon.arch.isEmpty())
                               ? QStringLiteral("%1 / %2").arg(m_beacon.os, m_beacon.arch)
                               : (!m_beacon.os.isEmpty() ? m_beacon.os : m_beacon.arch);
    m_osArchValue->setText(osArch.isEmpty() ? QStringLiteral("-") : osArch);
    m_internalIpValue->setText(m_beacon.internalIp.isEmpty() ? QStringLiteral("-") : m_beacon.internalIp);
    m_externalIpValue->setText(m_beacon.externalIp.isEmpty() ? QStringLiteral("-") : m_beacon.externalIp);

    const QString userText = m_beacon.integrity.isEmpty()
                                 ? m_beacon.username
                                 : QStringLiteral("%1 (%2)").arg(
                                       m_beacon.username.isEmpty() ? QStringLiteral("-") : m_beacon.username,
                                       m_beacon.integrity);
    m_userValue->setText(userText.isEmpty() ? QStringLiteral("-") : userText);

    QString procText = m_beacon.processName;
    if (m_beacon.pid > 0) {
        procText = procText.isEmpty()
                       ? QString::number(m_beacon.pid)
                       : QStringLiteral("%1 (%2)").arg(procText).arg(m_beacon.pid);
    }
    m_processValue->setText(procText.isEmpty() ? QStringLiteral("-") : procText);
    m_listenerValue->setText(m_beacon.listenerId.isEmpty() ? QStringLiteral("-") : m_beacon.listenerId);
    m_parentValue->setText(m_beacon.parentId.isEmpty() ? QStringLiteral("-") : m_beacon.parentId);
    m_lastSeenValue->setText(m_beacon.lastSeen.isEmpty() ? QStringLiteral("-") : m_beacon.lastSeen);
    m_tagsValue->setText(m_beacon.tags.isEmpty() ? QStringLiteral("-") : m_beacon.tags.join(QStringLiteral(", ")));

    if (resetEditors || (!m_sleepDirty && !m_sleepSpin->hasFocus() && !m_jitterSpin->hasFocus())) {
        const QSignalBlocker sleepBlocker(m_sleepSpin);
        const QSignalBlocker jitterBlocker(m_jitterSpin);
        m_sleepSpin->setValue(qMax(1, m_beacon.sleepSec));
        m_jitterSpin->setValue(qBound(0, m_beacon.jitterPct, 100));
        m_sleepDirty = false;
    }
    if (resetEditors || (!m_noteDirty && !m_noteEdit->hasFocus())) {
        const QSignalBlocker noteBlocker(m_noteEdit);
        m_noteEdit->setText(m_beacon.note);
        m_noteDirty = false;
    }
}

void BeaconInspectorDrawer::setFeedback(const QString& text, bool isError) {
    if (text.isEmpty()) {
        m_feedbackLabel->clear();
        m_feedbackLabel->hide();
        return;
    }
    const QColor fg = isError ? theme::Tokens::pillOfflineFg : theme::Tokens::pillOnlineFg;
    m_feedbackLabel->setStyleSheet(QStringLiteral("color: %1; font-size: 12px;").arg(fg.name()));
    m_feedbackLabel->setText(text);
    m_feedbackLabel->show();
}

void BeaconInspectorDrawer::onSaveSleepClicked() {
    if (!m_api || m_beacon.id.isEmpty()) {
        return;
    }
    const QString targetId = m_beacon.id;
    const int interval = m_sleepSpin->value();
    const int jitter = m_jitterSpin->value();

    m_saveSleepBtn->setEnabled(false);
    QPointer<BeaconInspectorDrawer> guard(this);
    m_api->postJson(
        QStringLiteral("/agents/%1/set_sleep").arg(targetId),
        QJsonObject{
            {QStringLiteral("interval"), interval},
            {QStringLiteral("jitter"), jitter},
        },
        [guard, targetId, interval, jitter](const QByteArray&, int status, const QString& err) {
            if (!guard || guard->m_beacon.id != targetId) {
                return;
            }
            guard->m_saveSleepBtn->setEnabled(true);
            if (!err.isEmpty() || status < 200 || status >= 300) {
                guard->setFeedback(
                    err.isEmpty() ? tr("保存 Sleep 失败 (HTTP %1)").arg(status) : err,
                    true);
                return;
            }
            guard->m_beacon.sleepSec = interval;
            guard->m_beacon.jitterPct = jitter;
            guard->m_sleepDirty = false;
            guard->setFeedback(tr("Sleep 参数已下发"), false);
        });
}

void BeaconInspectorDrawer::onSaveNoteClicked() {
    if (!m_api || m_beacon.id.isEmpty()) {
        return;
    }
    const QString targetId = m_beacon.id;
    const QString noteText = m_noteEdit->text();

    m_saveNoteBtn->setEnabled(false);
    QPointer<BeaconInspectorDrawer> guard(this);
    m_api->postJson(
        QStringLiteral("/agents/%1/note").arg(targetId),
        QJsonObject{{QStringLiteral("notes"), noteText}},
        [guard, targetId, noteText](const QByteArray&, int status, const QString& err) {
            if (!guard || guard->m_beacon.id != targetId) {
                return;
            }
            guard->m_saveNoteBtn->setEnabled(true);
            if (!err.isEmpty() || status < 200 || status >= 300) {
                guard->setFeedback(
                    err.isEmpty() ? tr("保存备注失败 (HTTP %1)").arg(status) : err,
                    true);
                return;
            }
            guard->m_beacon.note = noteText;
            guard->m_noteDirty = false;
            guard->setFeedback(tr("备注已保存"), false);
        });
}

} // namespace sovereign::ui
