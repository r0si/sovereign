#include "ui/workspaces/remote_desktop_workspace.h"

#include "core/app_state.h"
#include "net/transport_iface.h"
#include "ui/theme/theme_tokens.h"
#include "ui/workspaces/screen_canvas_widget.h"

#include <QComboBox>
#include <QDateTime>
#include <QFileDialog>
#include <QFrame>
#include <QHBoxLayout>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QJsonParseError>
#include <QLabel>
#include <QMessageBox>
#include <QPointer>
#include <QPushButton>
#include <QTimer>
#include <QToolButton>
#include <QUrl>
#include <QVBoxLayout>
#include <algorithm>

namespace sovereign::ui {
namespace {

QString formatHttpError(int status, const QString& err) {
    if (!err.isEmpty()) {
        return err;
    }
    return QObject::tr("HTTP %1").arg(status);
}

QJsonObject unwrapDataObject(const QByteArray& body) {
    QJsonParseError err{};
    const QJsonDocument doc = QJsonDocument::fromJson(body, &err);
    if (err.error != QJsonParseError::NoError || !doc.isObject()) {
        return {};
    }
    const QJsonObject root = doc.object();
    if (root.value(QStringLiteral("data")).isObject()) {
        return root.value(QStringLiteral("data")).toObject();
    }
    return root;
}

QByteArray decodeImageField(const QString& rawValue) {
    QString raw = rawValue.trimmed();
    if (raw.isEmpty()) {
        return {};
    }
    const qsizetype marker = raw.indexOf(QStringLiteral("base64,"));
    if (marker >= 0) {
        raw = raw.mid(marker + 7);
    }
    return QByteArray::fromBase64(raw.toLatin1());
}

QString qtButtonToString(int button) {
    if (button == static_cast<int>(Qt::RightButton)) {
        return QStringLiteral("right");
    }
    if (button == static_cast<int>(Qt::MiddleButton)) {
        return QStringLiteral("middle");
    }
    return QStringLiteral("left");
}

QString qtButtonToClickType(int button) {
    if (button == static_cast<int>(Qt::RightButton)) {
        return QStringLiteral("click_right");
    }
    if (button == static_cast<int>(Qt::MiddleButton)) {
        return QStringLiteral("click_middle");
    }
    return QStringLiteral("click");
}

QJsonArray qtModifiersToArray(int modifiers) {
    QJsonArray mods;
    if (modifiers & Qt::ControlModifier) {
        mods.append(QStringLiteral("ctrl"));
    }
    if (modifiers & Qt::AltModifier) {
        mods.append(QStringLiteral("alt"));
    }
    if (modifiers & Qt::ShiftModifier) {
        mods.append(QStringLiteral("shift"));
    }
    if (modifiers & Qt::MetaModifier) {
        mods.append(QStringLiteral("meta"));
    }
    return mods;
}

} // namespace

RemoteDesktopWorkspace::RemoteDesktopWorkspace(const core::Beacon& beacon,
                                               core::AppState* state,
                                               net::TransportIface* api,
                                               QWidget* parent)
    : QWidget(parent),
      m_beacon(beacon),
      m_state(state),
      m_api(api),
      m_pollTimer(new QTimer(this)) {
    setProperty("surface", QStringLiteral("canvas"));
    setMinimumHeight(280);

    setupUi();

    m_pollTimer->setInterval(1000);
    connect(m_pollTimer, &QTimer::timeout, this, &RemoteDesktopWorkspace::fetchLatestScreenshot);

    if (m_state) {
        connect(m_state, &core::AppState::screenFrameReceived,
                this, &RemoteDesktopWorkspace::onScreenFrameReceived);
        connect(m_state, &core::AppState::screenStreamError,
                this, &RemoteDesktopWorkspace::onScreenStreamError);
        connect(m_state, &core::AppState::taskUpdated,
                this, &RemoteDesktopWorkspace::onTaskUpdated);
    }

    updateToolbarState();
    if (m_api && !m_beacon.id.isEmpty()) {
        fetchLatestScreenshot();
    }
}

RemoteDesktopWorkspace::~RemoteDesktopWorkspace() {
    if (m_pollTimer) {
        m_pollTimer->stop();
    }
}

void RemoteDesktopWorkspace::setupUi() {
    auto* rootLayout = new QVBoxLayout(this);
    rootLayout->setContentsMargins(10, 8, 10, 8);
    rootLayout->setSpacing(6);

    auto* toolbar = new QFrame(this);
    toolbar->setProperty("panel", QStringLiteral("surface"));
    auto* tbLayout = new QHBoxLayout(toolbar);
    tbLayout->setContentsMargins(8, 6, 8, 6);
    tbLayout->setSpacing(6);

    m_startBtn = new QPushButton(tr("开始监控"), toolbar);
    m_startBtn->setObjectName(QStringLiteral("screenStartBtn"));
    m_startBtn->setProperty("variant", QStringLiteral("primary"));
    m_startBtn->setFixedHeight(26);
    connect(m_startBtn, &QPushButton::clicked, this, &RemoteDesktopWorkspace::startMonitoring);
    tbLayout->addWidget(m_startBtn);

    m_stopBtn = new QPushButton(tr("停止监控"), toolbar);
    m_stopBtn->setObjectName(QStringLiteral("screenStopBtn"));
    m_stopBtn->setFixedHeight(26);
    connect(m_stopBtn, &QPushButton::clicked, this, &RemoteDesktopWorkspace::stopMonitoring);
    tbLayout->addWidget(m_stopBtn);

    m_snapshotBtn = new QPushButton(tr("单次截屏"), toolbar);
    m_snapshotBtn->setObjectName(QStringLiteral("screenSnapshotBtn"));
    m_snapshotBtn->setFixedHeight(26);
    connect(m_snapshotBtn, &QPushButton::clicked, this, &RemoteDesktopWorkspace::requestSingleScreenshot);
    tbLayout->addWidget(m_snapshotBtn);

    auto* intervalLbl = new QLabel(tr("频率"), toolbar);
    intervalLbl->setProperty("role", QStringLiteral("muted"));
    tbLayout->addWidget(intervalLbl);

    m_intervalCombo = new QComboBox(toolbar);
    m_intervalCombo->setObjectName(QStringLiteral("screenIntervalCombo"));
    m_intervalCombo->setFixedHeight(26);
    m_intervalCombo->addItem(tr("1 秒/帧"), QStringLiteral("1"));
    m_intervalCombo->addItem(tr("2 秒/帧"), QStringLiteral("2"));
    m_intervalCombo->addItem(tr("5 秒/帧"), QStringLiteral("5"));
    m_intervalCombo->addItem(tr("10 秒/帧"), QStringLiteral("10"));
    m_intervalCombo->setCurrentIndex(1);
    tbLayout->addWidget(m_intervalCombo);

    auto* qualityLbl = new QLabel(tr("画质"), toolbar);
    qualityLbl->setProperty("role", QStringLiteral("muted"));
    tbLayout->addWidget(qualityLbl);

    m_qualityCombo = new QComboBox(toolbar);
    m_qualityCombo->setObjectName(QStringLiteral("screenQualityCombo"));
    m_qualityCombo->setFixedHeight(26);
    m_qualityCombo->addItem(tr("低 (low)"), QStringLiteral("low"));
    m_qualityCombo->addItem(tr("中 (medium)"), QStringLiteral("medium"));
    m_qualityCombo->addItem(tr("高 (high)"), QStringLiteral("high"));
    m_qualityCombo->setCurrentIndex(1);
    tbLayout->addWidget(m_qualityCombo);

    m_inputToggleBtn = new QToolButton(toolbar);
    m_inputToggleBtn->setObjectName(QStringLiteral("screenInputToggleBtn"));
    m_inputToggleBtn->setText(tr("键鼠控制"));
    m_inputToggleBtn->setCheckable(true);
    m_inputToggleBtn->setFixedHeight(26);
    m_inputToggleBtn->setStyleSheet(QStringLiteral(
        "QToolButton { border: 1px solid #D1D5DB; border-radius: 4px; padding: 2px 10px; background: #FFFFFF; color: #374151; }"
        "QToolButton:checked { background: #EFF6FF; border-color: #2563EB; color: #2563EB; font-weight: 600; }"));
    connect(m_inputToggleBtn, &QToolButton::toggled, this, &RemoteDesktopWorkspace::onInputToggled);
    tbLayout->addWidget(m_inputToggleBtn);

    m_saveBtn = new QPushButton(tr("保存截屏"), toolbar);
    m_saveBtn->setObjectName(QStringLiteral("screenSaveBtn"));
    m_saveBtn->setFixedHeight(26);
    connect(m_saveBtn, &QPushButton::clicked, this, &RemoteDesktopWorkspace::saveScreenshot);
    tbLayout->addWidget(m_saveBtn);

    tbLayout->addStretch(1);

    m_metaLabel = new QLabel(tr("空闲"), toolbar);
    m_metaLabel->setObjectName(QStringLiteral("screenMetaLabel"));
    m_metaLabel->setProperty("role", QStringLiteral("muted"));
    m_metaLabel->setFont(theme::Tokens::monoFont(8.5));
    tbLayout->addWidget(m_metaLabel);

    rootLayout->addWidget(toolbar);

    m_errorBanner = new QFrame(this);
    m_errorBanner->setObjectName(QStringLiteral("screenErrorBanner"));
    m_errorBanner->setStyleSheet(QStringLiteral(
        "#screenErrorBanner { background-color: #FEF2F2; border: 1px solid #FECACA; border-radius: 6px; }"));
    auto* errLayout = new QHBoxLayout(m_errorBanner);
    errLayout->setContentsMargins(10, 6, 10, 6);
    errLayout->setSpacing(8);
    m_errorLabel = new QLabel(m_errorBanner);
    m_errorLabel->setObjectName(QStringLiteral("screenErrorLabel"));
    m_errorLabel->setStyleSheet(QStringLiteral("color: #B91C1C; font-weight: 500;"));
    m_errorLabel->setWordWrap(true);
    errLayout->addWidget(m_errorLabel, 1);
    auto* errCloseBtn = new QToolButton(m_errorBanner);
    errCloseBtn->setText(tr("关闭"));
    errCloseBtn->setStyleSheet(QStringLiteral("color: #B91C1C;"));
    connect(errCloseBtn, &QToolButton::clicked, this, &RemoteDesktopWorkspace::clearErrorBanner);
    errLayout->addWidget(errCloseBtn);
    m_errorBanner->hide();
    rootLayout->addWidget(m_errorBanner);

    m_canvas = new ScreenCanvasWidget(this);
    m_canvas->setObjectName(QStringLiteral("screenCanvas"));
    connect(m_canvas, &ScreenCanvasWidget::remoteMouseEvent,
            this, &RemoteDesktopWorkspace::onRemoteMouseEvent);
    connect(m_canvas, &ScreenCanvasWidget::remoteKeyEvent,
            this, &RemoteDesktopWorkspace::onRemoteKeyEvent);
    connect(m_canvas, &ScreenCanvasWidget::frameUpdated,
            this, &RemoteDesktopWorkspace::onCanvasFrameUpdated);

    rootLayout->addWidget(m_canvas, 1);
}

QString RemoteDesktopWorkspace::agentPath(const QString& suffix) const {
    const QString encodedId = QString::fromLatin1(QUrl::toPercentEncoding(m_beacon.id));
    return QStringLiteral("/agents/%1%2").arg(encodedId, suffix);
}

void RemoteDesktopWorkspace::startMonitoring() {
    if (!m_api || m_beacon.id.isEmpty()) {
        return;
    }
    clearErrorBanner();

    const QString interval = m_intervalCombo ? m_intervalCombo->currentData().toString() : QStringLiteral("2");
    const QString quality = m_qualityCombo ? m_qualityCombo->currentData().toString() : QStringLiteral("medium");
    const QJsonObject payload{
        {QStringLiteral("interval"), interval.isEmpty() ? QStringLiteral("2") : interval},
        {QStringLiteral("quality"), quality.isEmpty() ? QStringLiteral("medium") : quality},
    };

    const int intervalSec = std::max(1, interval.toInt());
    m_pollTimer->setInterval(std::clamp(intervalSec * 500, 500, 2000));
    m_monitoring = true;
    updateToolbarState();
    m_pollTimer->start();

    QPointer<RemoteDesktopWorkspace> self(this);
    m_api->postJson(agentPath(QStringLiteral("/screen/start")),
                    payload,
                    [self](const QByteArray&, int status, const QString& err) {
                        if (!self) {
                            return;
                        }
                        if (!err.isEmpty() || status >= 400) {
                            self->m_monitoring = false;
                            self->m_pollTimer->stop();
                            self->updateToolbarState();
                            self->showErrorBanner(tr("启动屏幕监控失败: %1").arg(formatHttpError(status, err)));
                            return;
                        }
                        self->fetchLatestScreenshot();
                    });
    fetchLatestScreenshot();
}

void RemoteDesktopWorkspace::stopMonitoring() {
    m_monitoring = false;
    if (m_pollTimer) {
        m_pollTimer->stop();
    }
    if (m_inputToggleBtn && m_inputToggleBtn->isChecked()) {
        m_inputToggleBtn->setChecked(false);
    }
    updateToolbarState();

    if (!m_api || m_beacon.id.isEmpty()) {
        return;
    }
    clearErrorBanner();

    QPointer<RemoteDesktopWorkspace> self(this);
    m_api->postJson(agentPath(QStringLiteral("/screen/stop")),
                    QJsonObject{},
                    [self](const QByteArray&, int status, const QString& err) {
                        if (!self) {
                            return;
                        }
                        if (!err.isEmpty() || status >= 400) {
                            self->showErrorBanner(tr("停止屏幕监控失败: %1").arg(formatHttpError(status, err)));
                        }
                    });
}

void RemoteDesktopWorkspace::requestSingleScreenshot() {
    if (!m_api || m_beacon.id.isEmpty()) {
        return;
    }
    clearErrorBanner();

    QPointer<RemoteDesktopWorkspace> self(this);
    m_api->postJson(agentPath(QStringLiteral("/screenshot")),
                    QJsonObject{},
                    [self](const QByteArray&, int status, const QString& err) {
                        if (!self) {
                            return;
                        }
                        if (!err.isEmpty() || status >= 400) {
                            self->showErrorBanner(tr("请求截屏失败: %1").arg(formatHttpError(status, err)));
                            return;
                        }
                        self->fetchLatestScreenshot();
                    });
}

void RemoteDesktopWorkspace::fetchLatestScreenshot() {
    if (!m_api || m_beacon.id.isEmpty() || m_pollInFlight) {
        return;
    }
    m_pollInFlight = true;

    QPointer<RemoteDesktopWorkspace> self(this);
    m_api->get(agentPath(QStringLiteral("/screenshot?format=json")),
               [self](const QByteArray& body, int status, const QString& err) {
                   if (!self) {
                       return;
                   }
                   self->m_pollInFlight = false;
                   if (status == 404) {
                       return;
                   }
                   if (!err.isEmpty() || status >= 400) {
                       self->showErrorBanner(tr("获取屏幕画面失败: %1").arg(formatHttpError(status, err)));
                       return;
                   }

                   const QJsonObject obj = unwrapDataObject(body);
                   const QString captureId = obj.value(QStringLiteral("capture_id")).toString();
                   if (!captureId.isEmpty() && captureId == self->m_lastCaptureId) {
                       return;
                   }

                   QString imgStr = obj.value(QStringLiteral("image")).toString();
                   if (imgStr.isEmpty()) {
                       imgStr = obj.value(QStringLiteral("data")).toString();
                   }
                   const QByteArray bytes = decodeImageField(imgStr);
                   if (!bytes.isEmpty()) {
                       if (!captureId.isEmpty()) {
                           self->m_lastCaptureId = captureId;
                       }
                       self->m_canvas->submitJpegFrame(bytes);
                   }
               });
}

bool RemoteDesktopWorkspace::saveScreenshotToFile(const QString& filePath, QString* errorOut) const {
    if (!m_canvas || m_canvas->currentFrame().isNull()) {
        if (errorOut) {
            *errorOut = tr("当前没有可保存的屏幕画面。");
        }
        return false;
    }
    if (filePath.isEmpty()) {
        if (errorOut) {
            *errorOut = tr("保存路径为空。");
        }
        return false;
    }
    if (!m_canvas->currentFrame().save(filePath)) {
        if (errorOut) {
            *errorOut = tr("写入图片文件失败: %1").arg(filePath);
        }
        return false;
    }
    return true;
}

void RemoteDesktopWorkspace::saveScreenshot() {
    if (!m_canvas || m_canvas->currentFrame().isNull()) {
        showErrorBanner(tr("当前没有可保存的屏幕画面。"));
        return;
    }
    const QString host = m_beacon.hostname.isEmpty() ? m_beacon.id : m_beacon.hostname;
    const QString stamp = QDateTime::currentDateTime().toString(QStringLiteral("yyyyMMdd-HHmmss"));
    const QString defaultName = QStringLiteral("%1-%2.png").arg(host, stamp);
    const QString path = QFileDialog::getSaveFileName(
        this,
        tr("保存截屏"),
        defaultName,
        tr("PNG 图像 (*.png);;JPEG 图像 (*.jpg *.jpeg)"));
    if (path.isEmpty()) {
        return;
    }
    QString err;
    if (!saveScreenshotToFile(path, &err)) {
        showErrorBanner(err);
    }
}

void RemoteDesktopWorkspace::onInputToggled(bool checked) {
    if (m_canvas) {
        m_canvas->setInteractiveInputEnabled(checked);
    }
    if (!checked && m_api && !m_beacon.id.isEmpty()) {
        sendRemoteInput(QJsonObject{
            {QStringLiteral("type"), QStringLiteral("input_release")},
            {QStringLiteral("x"), 0},
            {QStringLiteral("y"), 0},
        });
    }
    updateToolbarState();
}

void RemoteDesktopWorkspace::onRemoteMouseEvent(const QString& action, int x, int y, int button) {
    QJsonObject payload{
        {QStringLiteral("x"), x},
        {QStringLiteral("y"), y},
    };

    if (action == QLatin1String("move")) {
        payload.insert(QStringLiteral("type"), QStringLiteral("move"));
    } else if (action == QLatin1String("mouse_down") || action == QLatin1String("mouse_up")) {
        payload.insert(QStringLiteral("type"), action);
        payload.insert(QStringLiteral("button"), qtButtonToString(button));
    } else if (action == QLatin1String("dblclick")) {
        payload.insert(QStringLiteral("type"), qtButtonToClickType(button));
        payload.insert(QStringLiteral("count"), 2);
    } else if (action == QLatin1String("wheel")) {
        payload.insert(QStringLiteral("type"), QStringLiteral("wheel"));
        payload.insert(QStringLiteral("delta"), button == 0 ? 1 : button);
    } else {
        payload.insert(QStringLiteral("type"), qtButtonToClickType(button));
        payload.insert(QStringLiteral("count"), 1);
    }

    sendRemoteInput(payload);
}

void RemoteDesktopWorkspace::onRemoteKeyEvent(const QString& action, const QString& key, int modifiers) {
    if (key.isEmpty()) {
        return;
    }
    QJsonObject payload{
        {QStringLiteral("type"), action},
        {QStringLiteral("x"), 0},
        {QStringLiteral("y"), 0},
        {QStringLiteral("key"), key},
    };
    const QJsonArray mods = qtModifiersToArray(modifiers);
    if (!mods.isEmpty()) {
        payload.insert(QStringLiteral("mods"), mods);
    }
    sendRemoteInput(payload);
}

void RemoteDesktopWorkspace::sendRemoteInput(const QJsonObject& payload) {
    if (!m_api || m_beacon.id.isEmpty()) {
        return;
    }
    const QString encodedId = QString::fromLatin1(QUrl::toPercentEncoding(m_beacon.id));
    const QString path = QStringLiteral("/api/agents/%1/input").arg(encodedId);

    QPointer<RemoteDesktopWorkspace> self(this);
    m_api->postJson(path, payload, [self](const QByteArray&, int status, const QString& err) {
        if (!self) {
            return;
        }
        if (status == 429) {
            return;
        }
        if (!err.isEmpty() || status >= 400) {
            self->showErrorBanner(tr("发送键鼠输入失败: %1").arg(formatHttpError(status, err)));
        }
    });
}

void RemoteDesktopWorkspace::onScreenFrameReceived(const QString& beaconId,
                                                   const QByteArray& imageBytes,
                                                   const QString& rect) {
    Q_UNUSED(rect);
    if (beaconId != m_beacon.id || imageBytes.isEmpty() || !m_canvas) {
        return;
    }
    m_canvas->submitJpegFrame(imageBytes);
}

void RemoteDesktopWorkspace::onScreenStreamError(const QString& beaconId, const QString& errorMessage) {
    if (beaconId != m_beacon.id) {
        return;
    }
    m_monitoring = false;
    if (m_pollTimer) {
        m_pollTimer->stop();
    }
    updateToolbarState();
    showErrorBanner(errorMessage.isEmpty() ? tr("远程屏幕流异常中断") : errorMessage);
}

void RemoteDesktopWorkspace::onTaskUpdated(const core::Task& task) {
    if (task.beaconId != m_beacon.id) {
        return;
    }
    if (task.type == QLatin1String("screenshot") || task.type == QLatin1String("screenshot_window")) {
        const QString lower = task.status.trimmed().toLower();
        if (lower == QLatin1String("completed") ||
            lower == QLatin1String("success") ||
            lower == QLatin1String("succeeded")) {
            fetchLatestScreenshot();
        } else if (lower == QLatin1String("failed") || lower == QLatin1String("error")) {
            showErrorBanner(task.output.isEmpty() ? tr("截屏任务失败") : task.output);
        }
    }
}

void RemoteDesktopWorkspace::onCanvasFrameUpdated(const QSize& remoteSize,
                                                  int decodedCount,
                                                  int droppedCount) {
    m_lastRemoteSize = remoteSize;
    m_decodedCount = decodedCount;
    m_droppedCount = droppedCount;
    updateToolbarState();
}

void RemoteDesktopWorkspace::updateToolbarState() {
    if (m_startBtn) {
        m_startBtn->setEnabled(!m_monitoring);
    }
    if (m_stopBtn) {
        m_stopBtn->setEnabled(m_monitoring);
    }
    if (m_saveBtn) {
        m_saveBtn->setEnabled(m_canvas && !m_canvas->currentFrame().isNull());
    }
    if (m_metaLabel) {
        const QString modeText = m_monitoring
            ? (m_inputToggleBtn && m_inputToggleBtn->isChecked() ? tr("监控+控制中") : tr("监控中"))
            : tr("空闲");
        if (m_lastRemoteSize.isValid() && !m_lastRemoteSize.isEmpty()) {
            m_metaLabel->setText(tr("%1 · %2x%3 · 已解码 %4 / 丢弃 %5")
                                     .arg(modeText)
                                     .arg(m_lastRemoteSize.width())
                                     .arg(m_lastRemoteSize.height())
                                     .arg(m_decodedCount)
                                     .arg(m_droppedCount));
        } else {
            m_metaLabel->setText(modeText);
        }
    }
}

void RemoteDesktopWorkspace::showErrorBanner(const QString& message) {
    if (m_errorLabel && m_errorBanner) {
        m_errorLabel->setText(message);
        m_errorBanner->show();
    }
}

void RemoteDesktopWorkspace::clearErrorBanner() {
    if (m_errorBanner) {
        m_errorBanner->hide();
    }
    if (m_errorLabel) {
        m_errorLabel->clear();
    }
}

} // namespace sovereign::ui
