#include "ui/dialogs/payload_dialog.h"

#include "core/app_state.h"
#include "net/transport_iface.h"
#include "ui/theme/theme_tokens.h"

#include <QApplication>
#include <QClipboard>
#include <QComboBox>
#include <QDialogButtonBox>
#include <QFile>
#include <QFileDialog>
#include <QFormLayout>
#include <QFrame>
#include <QHBoxLayout>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QJsonParseError>
#include <QLabel>
#include <QLineEdit>
#include <QPlainTextEdit>
#include <QPointer>
#include <QPushButton>
#include <QTimer>
#include <QToolButton>
#include <QUrlQuery>
#include <QVBoxLayout>

namespace sovereign::ui {
namespace {

QJsonObject unwrapJson(const QByteArray& body, bool* ok = nullptr) {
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

QString extractJsonId(const QJsonObject& obj, const QString& key) {
    const QJsonValue v = obj.value(key);
    if (v.isString()) return v.toString();
    if (v.isDouble()) return QString::number(v.toInteger());
    return {};
}

} // namespace

PayloadDialog::PayloadDialog(core::AppState* state,
                             net::TransportIface* api,
                             QWidget* parent)
    : QDialog(parent),
      m_state(state),
      m_api(api) {
    setWindowTitle(tr("生成载荷"));
    setModal(true);
    setMinimumWidth(520);

    m_pollTimer = new QTimer(this);
    m_pollTimer->setInterval(1200);
    connect(m_pollTimer, &QTimer::timeout, this, &PayloadDialog::pollBuildStatus);

    setupUi();
    populateListeners();
}

void PayloadDialog::setupUi() {
    auto* root = new QVBoxLayout(this);
    root->setContentsMargins(18, 16, 18, 16);
    root->setSpacing(12);

    m_errorBanner = new QFrame(this);
    m_errorBanner->setObjectName(QStringLiteral("payloadErrorBanner"));
    m_errorBanner->setStyleSheet(QStringLiteral(
        "#payloadErrorBanner { background-color: #FEF2F2; border: 1px solid #FECACA; border-radius: 6px; }"));
    auto* errLayout = new QHBoxLayout(m_errorBanner);
    errLayout->setContentsMargins(10, 6, 10, 6);
    m_errorLabel = new QLabel(m_errorBanner);
    m_errorLabel->setStyleSheet(QStringLiteral("color: #B91C1C; font-weight: 500;"));
    m_errorLabel->setWordWrap(true);
    errLayout->addWidget(m_errorLabel, 1);
    auto* errClose = new QToolButton(m_errorBanner);
    errClose->setText(tr("关闭"));
    errClose->setStyleSheet(QStringLiteral("color: #B91C1C;"));
    connect(errClose, &QToolButton::clicked, this, &PayloadDialog::clearErrorBanner);
    errLayout->addWidget(errClose);
    m_errorBanner->hide();
    root->addWidget(m_errorBanner);

    auto* form = new QFormLayout();
    form->setSpacing(10);

    m_osCombo = new QComboBox(this);
    m_osCombo->setObjectName(QStringLiteral("payloadOsCombo"));
    m_osCombo->addItems({QStringLiteral("windows"), QStringLiteral("linux")});
    form->addRow(tr("目标系统"), m_osCombo);

    m_archCombo = new QComboBox(this);
    m_archCombo->setObjectName(QStringLiteral("payloadArchCombo"));
    m_archCombo->addItems({QStringLiteral("amd64"), QStringLiteral("386"), QStringLiteral("arm64")});
    form->addRow(tr("架构"), m_archCombo);

    m_formatCombo = new QComboBox(this);
    m_formatCombo->setObjectName(QStringLiteral("payloadFormatCombo"));
    m_formatCombo->addItems({
        QStringLiteral("exe"),
        QStringLiteral("dll"),
        QStringLiteral("shellcode"),
        QStringLiteral("ps1"),
    });
    form->addRow(tr("输出格式"), m_formatCombo);

    m_listenerCombo = new QComboBox(this);
    m_listenerCombo->setObjectName(QStringLiteral("payloadListenerCombo"));
    form->addRow(tr("监听器"), m_listenerCombo);

    m_profileEdit = new QLineEdit(this);
    m_profileEdit->setObjectName(QStringLiteral("payloadProfileEdit"));
    m_profileEdit->setPlaceholderText(tr("留空使用监听器默认 Profile"));
    form->addRow(tr("Profile"), m_profileEdit);

    m_filenameEdit = new QLineEdit(this);
    m_filenameEdit->setObjectName(QStringLiteral("payloadFilenameEdit"));
    m_filenameEdit->setPlaceholderText(tr("可选输出文件名，如 beacon.exe"));
    form->addRow(tr("文件名"), m_filenameEdit);

    root->addLayout(form);

    auto* actionRow = new QHBoxLayout();
    actionRow->setSpacing(8);

    m_generateBtn = new QPushButton(tr("构建载荷"), this);
    m_generateBtn->setObjectName(QStringLiteral("payloadGenerateBtn"));
    m_generateBtn->setProperty("primary", true);
    connect(m_generateBtn, &QPushButton::clicked, this, &PayloadDialog::generatePayload);
    actionRow->addWidget(m_generateBtn);

    m_cradleBtn = new QPushButton(tr("生成下载指令"), this);
    m_cradleBtn->setObjectName(QStringLiteral("payloadCradleBtn"));
    connect(m_cradleBtn, &QPushButton::clicked, this, &PayloadDialog::generateOneLiner);
    actionRow->addWidget(m_cradleBtn);

    m_downloadBtn = new QPushButton(tr("保存载荷"), this);
    m_downloadBtn->setObjectName(QStringLiteral("payloadDownloadBtn"));
    m_downloadBtn->setEnabled(false);
    connect(m_downloadBtn, &QPushButton::clicked, this, &PayloadDialog::downloadCurrentBuild);
    actionRow->addWidget(m_downloadBtn);

    actionRow->addStretch(1);
    root->addLayout(actionRow);

    m_buildStatusLabel = new QLabel(tr("状态：就绪"), this);
    m_buildStatusLabel->setProperty("role", QStringLiteral("secondary"));
    root->addWidget(m_buildStatusLabel);

    auto* cradleHeader = new QHBoxLayout();
    auto* cradleLbl = new QLabel(tr("下载指令 / Cradle"), this);
    cradleLbl->setProperty("role", QStringLiteral("secondary"));
    cradleHeader->addWidget(cradleLbl);
    cradleHeader->addStretch(1);
    m_copyCradleBtn = new QPushButton(tr("复制指令"), this);
    m_copyCradleBtn->setFixedHeight(24);
    connect(m_copyCradleBtn, &QPushButton::clicked, this, &PayloadDialog::copyCradle);
    cradleHeader->addWidget(m_copyCradleBtn);
    root->addLayout(cradleHeader);

    m_cradleEdit = new QPlainTextEdit(this);
    m_cradleEdit->setObjectName(QStringLiteral("payloadCradleEdit"));
    m_cradleEdit->setReadOnly(true);
    m_cradleEdit->setFont(theme::Tokens::monoFont(9.0));
    m_cradleEdit->setFixedHeight(110);
    m_cradleEdit->setPlaceholderText(tr("点击“生成下载指令”可生成一行式上线命令..."));
    root->addWidget(m_cradleEdit);

    auto* buttons = new QDialogButtonBox(QDialogButtonBox::Close, this);
    buttons->button(QDialogButtonBox::Close)->setText(tr("关闭"));
    connect(buttons, &QDialogButtonBox::rejected, this, &QDialog::reject);
    root->addWidget(buttons);
}

void PayloadDialog::populateListeners() {
    m_listenerCombo->clear();
    if (!m_state) return;
    for (const core::Listener& l : m_state->listeners()) {
        const QString title = QStringLiteral("%1 (%2://%3:%4)")
                                  .arg(l.name.isEmpty() ? l.id : l.name,
                                       l.protocol,
                                       l.host,
                                       QString::number(l.port));
        m_listenerCombo->addItem(title, l.id);
    }
}

QString PayloadDialog::targetOs() const { return m_osCombo->currentText(); }
QString PayloadDialog::targetArch() const { return m_archCombo->currentText(); }
QString PayloadDialog::payloadFormat() const { return m_formatCombo->currentText(); }
QString PayloadDialog::selectedListenerId() const { return m_listenerCombo->currentData().toString(); }
QString PayloadDialog::cradleText() const { return m_cradleEdit->toPlainText(); }

void PayloadDialog::generatePayload() {
    if (!m_api) return;
    const QString listenerId = selectedListenerId();
    if (listenerId.isEmpty()) {
        showErrorBanner(tr("请先选择监听器"));
        return;
    }

    clearErrorBanner();
    const QString os = targetOs();
    const QString fmt = payloadFormat();
    QString endpoint = QStringLiteral("/generate/%1").arg(fmt);
    if (os == QLatin1String("linux") && (fmt == QLatin1String("exe") || fmt == QLatin1String("elf"))) {
        endpoint = QStringLiteral("/generate/linux");
    }

    QUrlQuery form;
    form.addQueryItem(QStringLiteral("listener_id"), listenerId);
    form.addQueryItem(QStringLiteral("architecture"), targetArch());
    if (!m_profileEdit->text().trimmed().isEmpty()) {
        form.addQueryItem(QStringLiteral("profile"), m_profileEdit->text().trimmed());
    }
    if (!m_filenameEdit->text().trimmed().isEmpty()) {
        form.addQueryItem(QStringLiteral("filename"), m_filenameEdit->text().trimmed());
    }

    m_generateBtn->setEnabled(false);
    m_downloadBtn->setEnabled(false);
    m_lastBuildId.clear();
    m_buildStatusLabel->setText(tr("状态：正在提交构建任务..."));

    QPointer<PayloadDialog> self(this);
    m_api->postRaw(endpoint,
                   form.toString(QUrl::FullyEncoded).toUtf8(),
                   QStringLiteral("application/x-www-form-urlencoded"),
                   [self](const QByteArray& body, int status, const QString& err) {
                       if (!self) return;
                       self->m_generateBtn->setEnabled(true);
                       if (status < 200 || status >= 300 || !err.isEmpty()) {
                           const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                           self->m_buildStatusLabel->setText(tr("状态：构建请求失败"));
                           self->showErrorBanner(tr("载荷构建失败：%1").arg(detail));
                           return;
                       }
                       bool ok = false;
                       const QJsonObject obj = unwrapJson(body, &ok);
                       if (!ok) {
                           self->showErrorBanner(tr("解析构建响应失败"));
                           return;
                       }
                       const QString buildId = extractJsonId(obj, QStringLiteral("build_id"));
                       if (!buildId.isEmpty()) {
                           self->m_lastBuildId = buildId;
                           const QString bStatus = obj.value(QStringLiteral("status")).toString().toLower();
                           if (bStatus == QLatin1String("completed") ||
                               bStatus == QLatin1String("ready") ||
                               bStatus == QLatin1String("success")) {
                               self->m_buildStatusLabel->setText(tr("状态：构建完成 (ID: %1)").arg(buildId));
                               self->m_downloadBtn->setEnabled(true);
                           } else {
                               self->m_buildStatusLabel->setText(tr("状态：构建中 (ID: %1)...").arg(buildId));
                               self->m_downloadBtn->setEnabled(false);
                               self->m_pollTimer->start();
                           }
                           emit self->buildSubmitted(buildId);
                       } else if (obj.contains(QStringLiteral("code")) ||
                                  obj.contains(QStringLiteral("script")) ||
                                  obj.contains(QStringLiteral("command"))) {
                           QString script = obj.value(QStringLiteral("code")).toString();
                           if (script.isEmpty()) script = obj.value(QStringLiteral("script")).toString();
                           if (script.isEmpty()) script = obj.value(QStringLiteral("command")).toString();
                           self->m_cradleEdit->setPlainText(script);
                           self->m_buildStatusLabel->setText(tr("状态：已生成脚本"));
                       } else {
                           self->m_buildStatusLabel->setText(tr("状态：已提交"));
                       }
                   });
}

void PayloadDialog::pollBuildStatus() {
    if (!m_api || m_lastBuildId.isEmpty()) {
        m_pollTimer->stop();
        return;
    }
    const QString buildId = m_lastBuildId;
    QPointer<PayloadDialog> self(this);
    m_api->get(QStringLiteral("/generate/builds/%1").arg(buildId),
               [self, buildId](const QByteArray& body, int status, const QString& err) {
                   if (!self) return;
                   if (status < 200 || status >= 300 || !err.isEmpty()) {
                       self->m_pollTimer->stop();
                       const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                       self->showErrorBanner(tr("查询构建进度失败：%1").arg(detail));
                       return;
                   }
                   bool ok = false;
                   const QJsonObject obj = unwrapJson(body, &ok);
                   if (!ok) return;
                   const QString bStatus = obj.value(QStringLiteral("status")).toString().toLower();
                   if (bStatus == QLatin1String("success") ||
                       bStatus == QLatin1String("completed") ||
                       bStatus == QLatin1String("ready")) {
                       self->m_pollTimer->stop();
                       self->m_buildStatusLabel->setText(tr("状态：构建完成 (ID: %1)").arg(buildId));
                       self->m_downloadBtn->setEnabled(true);
                   } else if (bStatus == QLatin1String("failed") || bStatus == QLatin1String("error")) {
                       self->m_pollTimer->stop();
                       const QString bErr = obj.value(QStringLiteral("error")).toString();
                       self->m_buildStatusLabel->setText(tr("状态：构建失败"));
                       self->showErrorBanner(bErr.isEmpty() ? tr("构建失败") : bErr);
                   }
               });
}

void PayloadDialog::generateOneLiner() {
    if (!m_api) return;
    const QString listenerId = selectedListenerId();
    if (listenerId.isEmpty()) {
        showErrorBanner(tr("请先选择监听器"));
        return;
    }

    clearErrorBanner();
    QUrlQuery form;
    form.addQueryItem(QStringLiteral("listener_id"), listenerId);
    const QString payloadType = (targetOs() == QLatin1String("linux")) ? QStringLiteral("linux") : payloadFormat();
    form.addQueryItem(QStringLiteral("payload_type"), payloadType);
    form.addQueryItem(QStringLiteral("architecture"), targetArch());
    if (!m_profileEdit->text().trimmed().isEmpty()) {
        form.addQueryItem(QStringLiteral("profile"), m_profileEdit->text().trimmed());
    }

    QPointer<PayloadDialog> self(this);
    m_api->postRaw(QStringLiteral("/generate/one-liner"),
                   form.toString(QUrl::FullyEncoded).toUtf8(),
                   QStringLiteral("application/x-www-form-urlencoded"),
                   [self](const QByteArray& body, int status, const QString& err) {
                       if (!self) return;
                       if (status < 200 || status >= 300 || !err.isEmpty()) {
                           const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                           self->showErrorBanner(tr("生成下载指令失败：%1").arg(detail));
                           return;
                       }
                       bool ok = false;
                       const QJsonObject obj = unwrapJson(body, &ok);
                       if (!ok) {
                           self->showErrorBanner(tr("解析下载指令响应失败"));
                           return;
                       }
                       QString cmd;
                       const QJsonValue typesVal = obj.value(QStringLiteral("types"));
                       if (typesVal.isArray()) {
                           const QJsonArray arr = typesVal.toArray();
                           for (const QJsonValue& item : arr) {
                               if (item.isObject()) {
                                   const QString c = item.toObject().value(QStringLiteral("command")).toString();
                                   if (!c.isEmpty()) {
                                       cmd = c;
                                       break;
                                   }
                               } else if (item.isString() && !item.toString().isEmpty()) {
                                   cmd = item.toString();
                                   break;
                               }
                           }
                       } else if (typesVal.isObject()) {
                           const QJsonObject typesObj = typesVal.toObject();
                           for (const char* preferred : {"powershell", "ps1", "curl", "wget", "bash", "sh"}) {
                               const QString v = typesObj.value(QString::fromLatin1(preferred)).toString();
                               if (!v.isEmpty()) {
                                   cmd = v;
                                   break;
                               }
                           }
                           if (cmd.isEmpty()) {
                               for (auto it = typesObj.constBegin(); it != typesObj.constEnd(); ++it) {
                                   if (it.value().isString() && !it.value().toString().isEmpty()) {
                                       cmd = it.value().toString();
                                       break;
                                   }
                               }
                           }
                       }
                       if (cmd.isEmpty()) cmd = obj.value(QStringLiteral("download_url")).toString();
                       if (cmd.isEmpty()) cmd = obj.value(QStringLiteral("code")).toString();
                       if (cmd.isEmpty()) {
                           self->showErrorBanner(tr("响应中未包含可用的下载指令"));
                           return;
                       }
                       self->m_cradleEdit->setPlainText(cmd);
                   });
}

void PayloadDialog::copyCradle() {
    const QString txt = m_cradleEdit->toPlainText();
    if (!txt.isEmpty() && QApplication::clipboard()) {
        QApplication::clipboard()->setText(txt);
    }
}

void PayloadDialog::downloadCurrentBuild() {
    if (!m_api || m_lastBuildId.isEmpty()) return;
    const QString defaultName = m_filenameEdit->text().trimmed().isEmpty()
        ? QStringLiteral("sovereign-payload.%1").arg(payloadFormat())
        : m_filenameEdit->text().trimmed();
    const QString savePath = QFileDialog::getSaveFileName(this, tr("保存载荷文件"), defaultName);
    if (savePath.isEmpty()) return;

    QPointer<PayloadDialog> self(this);
    m_api->get(QStringLiteral("/generate/builds/%1/download").arg(m_lastBuildId),
               [self, savePath](const QByteArray& body, int status, const QString& err) {
                   if (!self) return;
                   if (status < 200 || status >= 300 || !err.isEmpty()) {
                       const QString detail = err.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : err;
                       self->showErrorBanner(tr("下载载荷失败：%1").arg(detail));
                       return;
                   }
                   QFile file(savePath);
                   if (!file.open(QIODevice::WriteOnly)) {
                       self->showErrorBanner(tr("写入文件失败：%1").arg(file.errorString()));
                       return;
                   }
                   file.write(body);
                   self->m_buildStatusLabel->setText(tr("状态：已保存到 %1").arg(savePath));
               });
}

void PayloadDialog::showErrorBanner(const QString& message) {
    if (!m_errorBanner || !m_errorLabel) return;
    m_errorLabel->setText(message);
    m_errorBanner->show();
}

void PayloadDialog::clearErrorBanner() {
    if (!m_errorBanner) return;
    m_errorBanner->hide();
    if (m_errorLabel) m_errorLabel->clear();
}

} // namespace sovereign::ui
