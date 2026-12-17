#include "ui/workspaces/terminal_workspace.h"

#include "core/app_state.h"
#include "net/transport_iface.h"
#include "ui/theme/svg_icon_provider.h"
#include "ui/theme/theme_tokens.h"

#include <QAbstractItemView>
#include <QCompleter>
#include <QDateTime>
#include <QFile>
#include <QFileDialog>
#include <QFrame>
#include <QHBoxLayout>
#include <QJsonObject>
#include <QKeyEvent>
#include <QKeySequence>
#include <QLabel>
#include <QLineEdit>
#include <QMessageBox>
#include <QPalette>
#include <QPlainTextEdit>
#include <QPointer>
#include <QPushButton>
#include <QScrollBar>
#include <QShortcut>
#include <QStringListModel>
#include <QTextBlock>
#include <QTextCharFormat>
#include <QTextCursor>
#include <QTextDocument>
#include <QTextFragment>
#include <QTimer>
#include <QToolButton>
#include <QVBoxLayout>

namespace sovereign::ui {
namespace {

constexpr int kKindFormatProperty = QTextFormat::UserProperty + 1;
constexpr int kMaxTrackedTasks = 2000;

const QStringList& builtinCommands() {
    static const QStringList kCommands{
        QStringLiteral("shell"),
        QStringLiteral("ls"),
        QStringLiteral("ps"),
        QStringLiteral("download"),
        QStringLiteral("upload"),
        QStringLiteral("sleep"),
        QStringLiteral("bof"),
        QStringLiteral("screenshot"),
        QStringLiteral("whoami"),
        QStringLiteral("pwd"),
        QStringLiteral("cd"),
        QStringLiteral("cat"),
        QStringLiteral("kill"),
        QStringLiteral("persist"),
        QStringLiteral("token"),
        QStringLiteral("help"),
    };
    return kCommands;
}

QString normalizeLineEndings(QString text) {
    text.replace(QStringLiteral("\r\n"), QStringLiteral("\n"));
    text.replace(QLatin1Char('\r'), QLatin1Char('\n'));
    if (!text.endsWith(QLatin1Char('\n'))) {
        text.append(QLatin1Char('\n'));
    }
    return text;
}

bool isErrorTaskStatus(const QString& status) {
    const QString lower = status.trimmed().toLower();
    return lower == QLatin1String("failed") ||
           lower == QLatin1String("error") ||
           lower == QLatin1String("timeout") ||
           lower == QLatin1String("cancelled") ||
           lower == QLatin1String("canceled");
}

bool isCompletedTaskStatus(const QString& status) {
    const QString lower = status.trimmed().toLower();
    return lower == QLatin1String("completed") ||
           lower == QLatin1String("success") ||
           lower == QLatin1String("succeeded");
}

} // namespace

TerminalWorkspace::TerminalWorkspace(const core::Beacon& beacon,
                                     core::AppState* state,
                                     net::TransportIface* api,
                                     QWidget* parent)
    : QWidget(parent),
      m_beacon(beacon),
      m_state(state),
      m_api(api) {
    setProperty("surface", QStringLiteral("canvas"));
    setMinimumHeight(240);

    m_flushTimer = new QTimer(this);
    m_flushTimer->setSingleShot(true);
    m_flushTimer->setInterval(kCoalesceIntervalMs);
    connect(m_flushTimer, &QTimer::timeout, this, &TerminalWorkspace::flushOutputNow);

    setupUi();
    applyTheme();
    updateBeaconBadge();

    if (m_state) {
        connect(m_state, &core::AppState::taskUpdated,
                this, &TerminalWorkspace::onTaskUpdated);
        connect(m_state, &core::AppState::beaconOutputChunk,
                this, &TerminalWorkspace::onBeaconOutputChunk);
        connect(m_state, &core::AppState::beaconUpserted,
                this, &TerminalWorkspace::onBeaconUpserted);
    }

    setFocusPolicy(Qt::StrongFocus);
    setFocusProxy(m_inputEdit);
}

void TerminalWorkspace::setupUi() {
    auto* rootLayout = new QVBoxLayout(this);
    rootLayout->setContentsMargins(10, 8, 10, 8);
    rootLayout->setSpacing(6);

    // Toolbar
    auto* toolbar = new QFrame(this);
    toolbar->setProperty("panel", QStringLiteral("surface"));
    auto* tbLayout = new QHBoxLayout(toolbar);
    tbLayout->setContentsMargins(8, 5, 8, 5);
    tbLayout->setSpacing(6);

    m_beaconBadge = new QLabel(toolbar);
    m_beaconBadge->setObjectName(QStringLiteral("terminalBeaconBadge"));
    m_beaconBadge->setStyleSheet(QStringLiteral(
        "QLabel { background-color: #F1F3F6; border: 1px solid #E5E7EB; border-radius: 4px; "
        "padding: 2px 8px; color: #111827; font-weight: 600; }"));
    tbLayout->addWidget(m_beaconBadge);

    tbLayout->addStretch(1);

    m_themeToggleBtn = new QToolButton(toolbar);
    m_themeToggleBtn->setObjectName(QStringLiteral("terminalThemeToggleBtn"));
    m_themeToggleBtn->setCheckable(true);
    m_themeToggleBtn->setFixedHeight(26);
    m_themeToggleBtn->setText(tr("浅色终端"));
    m_themeToggleBtn->setToolTip(tr("切换浅色纸面 / 暗色石板终端主题"));
    connect(m_themeToggleBtn, &QToolButton::toggled, this, [this](bool checked) {
        setTerminalTheme(checked ? TerminalTheme::DarkSlate : TerminalTheme::PaperLight);
    });
    tbLayout->addWidget(m_themeToggleBtn);

    m_searchToggleBtn = new QToolButton(toolbar);
    m_searchToggleBtn->setObjectName(QStringLiteral("terminalSearchToggleBtn"));
    m_searchToggleBtn->setCheckable(true);
    m_searchToggleBtn->setFixedHeight(26);
    m_searchToggleBtn->setIcon(theme::svgIcon(QStringLiteral("search"), theme::Tokens::textSecondary, 14));
    m_searchToggleBtn->setToolButtonStyle(Qt::ToolButtonTextBesideIcon);
    m_searchToggleBtn->setText(tr("搜索 (Ctrl+F)"));
    connect(m_searchToggleBtn, &QToolButton::clicked, this, &TerminalWorkspace::toggleSearchBar);
    tbLayout->addWidget(m_searchToggleBtn);

    m_clearBtn = new QPushButton(tr("清空"), toolbar);
    m_clearBtn->setObjectName(QStringLiteral("terminalClearBtn"));
    m_clearBtn->setFixedHeight(26);
    connect(m_clearBtn, &QPushButton::clicked, this, &TerminalWorkspace::clearOutput);
    tbLayout->addWidget(m_clearBtn);

    m_exportBtn = new QPushButton(tr("导出日志"), toolbar);
    m_exportBtn->setObjectName(QStringLiteral("terminalExportBtn"));
    m_exportBtn->setFixedHeight(26);
    connect(m_exportBtn, &QPushButton::clicked, this, &TerminalWorkspace::exportLog);
    tbLayout->addWidget(m_exportBtn);

    rootLayout->addWidget(toolbar);

    // Inline search bar (hidden unless Ctrl+F / search button toggled)
    m_searchBar = new QFrame(this);
    m_searchBar->setObjectName(QStringLiteral("terminalSearchBar"));
    m_searchBar->setProperty("panel", QStringLiteral("surface"));
    auto* searchLayout = new QHBoxLayout(m_searchBar);
    searchLayout->setContentsMargins(8, 4, 8, 4);
    searchLayout->setSpacing(6);

    m_searchEdit = new QLineEdit(m_searchBar);
    m_searchEdit->setObjectName(QStringLiteral("terminalSearchEdit"));
    m_searchEdit->setPlaceholderText(tr("在终端输出中搜索..."));
    m_searchEdit->setClearButtonEnabled(true);
    m_searchEdit->installEventFilter(this);
    connect(m_searchEdit, &QLineEdit::returnPressed, this, &TerminalWorkspace::findNext);
    connect(m_searchEdit, &QLineEdit::textChanged, this, [this](const QString& text) {
        if (text.isEmpty() && m_searchStatusLabel) {
            m_searchStatusLabel->clear();
        }
    });
    searchLayout->addWidget(m_searchEdit, 1);

    m_searchStatusLabel = new QLabel(m_searchBar);
    m_searchStatusLabel->setObjectName(QStringLiteral("terminalSearchStatusLabel"));
    m_searchStatusLabel->setProperty("role", QStringLiteral("muted"));
    searchLayout->addWidget(m_searchStatusLabel);

    m_searchPrevBtn = new QToolButton(m_searchBar);
    m_searchPrevBtn->setObjectName(QStringLiteral("terminalSearchPrevBtn"));
    m_searchPrevBtn->setText(tr("上一个"));
    connect(m_searchPrevBtn, &QToolButton::clicked, this, &TerminalWorkspace::findPrevious);
    searchLayout->addWidget(m_searchPrevBtn);

    m_searchNextBtn = new QToolButton(m_searchBar);
    m_searchNextBtn->setObjectName(QStringLiteral("terminalSearchNextBtn"));
    m_searchNextBtn->setText(tr("下一个"));
    connect(m_searchNextBtn, &QToolButton::clicked, this, &TerminalWorkspace::findNext);
    searchLayout->addWidget(m_searchNextBtn);

    m_searchCloseBtn = new QToolButton(m_searchBar);
    m_searchCloseBtn->setObjectName(QStringLiteral("terminalSearchCloseBtn"));
    m_searchCloseBtn->setText(tr("关闭"));
    connect(m_searchCloseBtn, &QToolButton::clicked, this, [this]() {
        m_searchBar->hide();
        m_searchToggleBtn->setChecked(false);
        m_inputEdit->setFocus();
    });
    searchLayout->addWidget(m_searchCloseBtn);

    m_searchBar->hide();
    rootLayout->addWidget(m_searchBar);

    // Output view
    m_outputView = new QPlainTextEdit(this);
    m_outputView->setObjectName(QStringLiteral("terminalOutputView"));
    m_outputView->setReadOnly(true);
    m_outputView->setUndoRedoEnabled(false);
    m_outputView->setMaximumBlockCount(kMaxOutputBlocks);
    m_outputView->setFont(theme::Tokens::monoFont());
    m_outputView->setLineWrapMode(QPlainTextEdit::WidgetWidth);
    rootLayout->addWidget(m_outputView, 1);

    // Input bar
    auto* inputFrame = new QFrame(this);
    inputFrame->setProperty("panel", QStringLiteral("surface"));
    auto* inputLayout = new QHBoxLayout(inputFrame);
    inputLayout->setContentsMargins(8, 5, 8, 5);
    inputLayout->setSpacing(6);

    m_promptLabel = new QLabel(inputFrame);
    m_promptLabel->setObjectName(QStringLiteral("terminalPromptLabel"));
    m_promptLabel->setFont(theme::Tokens::monoFont());
    m_promptLabel->setStyleSheet(QStringLiteral("color: #2563EB; font-weight: 600;"));
    inputLayout->addWidget(m_promptLabel);

    m_inputEdit = new QLineEdit(inputFrame);
    m_inputEdit->setObjectName(QStringLiteral("terminalInputEdit"));
    m_inputEdit->setFont(theme::Tokens::monoFont());
    m_inputEdit->setPlaceholderText(tr("输入命令 (Enter 发送，↑/↓ 历史，Tab/输入自动补全)..."));
    m_inputEdit->installEventFilter(this);

    auto* completerModel = new QStringListModel(builtinCommands(), this);
    m_completer = new QCompleter(completerModel, this);
    m_completer->setCaseSensitivity(Qt::CaseInsensitive);
    m_completer->setFilterMode(Qt::MatchStartsWith);
    m_completer->setCompletionMode(QCompleter::PopupCompletion);
    m_inputEdit->setCompleter(m_completer);

    connect(m_inputEdit, &QLineEdit::returnPressed, this, [this]() {
        submitCommand(m_inputEdit->text());
    });
    inputLayout->addWidget(m_inputEdit, 1);

    m_sendBtn = new QPushButton(tr("发送"), inputFrame);
    m_sendBtn->setObjectName(QStringLiteral("terminalSendBtn"));
    m_sendBtn->setProperty("variant", QStringLiteral("primary"));
    m_sendBtn->setFixedHeight(28);
    connect(m_sendBtn, &QPushButton::clicked, this, [this]() {
        submitCommand(m_inputEdit->text());
    });
    inputLayout->addWidget(m_sendBtn);

    rootLayout->addWidget(inputFrame);

    m_findShortcut = new QShortcut(QKeySequence::Find, this);
    m_findShortcut->setContext(Qt::WidgetWithChildrenShortcut);
    connect(m_findShortcut, &QShortcut::activated, this, [this]() {
        if (m_searchBar->isHidden()) {
            m_searchBar->show();
            m_searchToggleBtn->setChecked(true);
        }
        m_searchEdit->setFocus();
        m_searchEdit->selectAll();
    });
}

void TerminalWorkspace::updateBeaconBadge() {
    const QString host = m_beacon.hostname.isEmpty() ? m_beacon.id : m_beacon.hostname;
    const QString user = m_beacon.username.isEmpty() ? QStringLiteral("unknown") : m_beacon.username;
    const QString ip = !m_beacon.internalIp.isEmpty()
        ? m_beacon.internalIp
        : (!m_beacon.externalIp.isEmpty() ? m_beacon.externalIp : QStringLiteral("-"));

    if (m_beaconBadge) {
        m_beaconBadge->setText(QStringLiteral("%1 / %2@%3").arg(host, user, ip));
    }
    if (m_promptLabel) {
        m_promptLabel->setText(QStringLiteral("%1>").arg(host));
    }
}

TerminalWorkspace::ChunkKind TerminalWorkspace::parseChunkKind(const QString& kind) {
    const QString lower = kind.trimmed().toLower();
    if (lower == QLatin1String("prompt") || lower == QLatin1String("command")) {
        return ChunkKind::Command;
    }
    if (lower == QLatin1String("success")) {
        return ChunkKind::Success;
    }
    if (lower == QLatin1String("error") || lower == QLatin1String("stderr")) {
        return ChunkKind::Error;
    }
    if (lower == QLatin1String("muted") || lower == QLatin1String("timestamp") || lower == QLatin1String("system")) {
        return ChunkKind::Muted;
    }
    return ChunkKind::Stdout;
}

QColor TerminalWorkspace::colorForKind(ChunkKind kind) const {
    if (m_theme == TerminalTheme::DarkSlate) {
        switch (kind) {
        case ChunkKind::Command:
            return QColor(QStringLiteral("#60A5FA"));
        case ChunkKind::Success:
            return QColor(QStringLiteral("#34D399"));
        case ChunkKind::Error:
            return QColor(QStringLiteral("#F87171"));
        case ChunkKind::Muted:
            return QColor(QStringLiteral("#9CA3AF"));
        case ChunkKind::Stdout:
        default:
            return QColor(QStringLiteral("#E5E7EB"));
        }
    }

    switch (kind) {
    case ChunkKind::Command:
        return theme::Tokens::accent;          // #2563EB
    case ChunkKind::Success:
        return theme::Tokens::pillOnlineFg;    // #047857
    case ChunkKind::Error:
        return theme::Tokens::pillOfflineFg;   // #B91C1C
    case ChunkKind::Muted:
        return theme::Tokens::textMuted;       // #6B7280
    case ChunkKind::Stdout:
    default:
        return theme::Tokens::terminalPaperFg; // #111827
    }
}

void TerminalWorkspace::applyTheme() {
    const bool dark = (m_theme == TerminalTheme::DarkSlate);
    const QColor bg = dark ? theme::Tokens::terminalSlateBg : theme::Tokens::terminalPaperBg;
    const QColor fg = dark ? QColor(QStringLiteral("#E5E7EB")) : theme::Tokens::terminalPaperFg;
    const QString border = dark ? QStringLiteral("#334155") : QStringLiteral("#E5E7EB");
    const QString selBg = dark ? QStringLiteral("#334155") : QStringLiteral("#DBEAFE");

    if (m_themeToggleBtn) {
        const bool blocked = m_themeToggleBtn->blockSignals(true);
        m_themeToggleBtn->setChecked(dark);
        m_themeToggleBtn->setText(dark ? tr("暗色终端") : tr("浅色终端"));
        m_themeToggleBtn->blockSignals(blocked);
    }

    if (m_outputView) {
        QPalette pal = m_outputView->palette();
        pal.setColor(QPalette::Base, bg);
        pal.setColor(QPalette::Text, fg);
        m_outputView->setPalette(pal);

        m_outputView->setStyleSheet(QStringLiteral(
            "QPlainTextEdit { background-color: %1; color: %2; border: 1px solid %3; "
            "border-radius: 6px; padding: 6px 8px; selection-background-color: %4; selection-color: %2; }")
                                        .arg(bg.name(), fg.name(), border, selBg));

        // Re-tint already rendered non-stdout fragments to match the active theme.
        QTextDocument* doc = m_outputView->document();
        if (doc && !doc->isEmpty()) {
            struct FormatSpan {
                int start = 0;
                int length = 0;
                ChunkKind kind = ChunkKind::Stdout;
            };
            QList<FormatSpan> spans;
            for (QTextBlock block = doc->begin(); block.isValid(); block = block.next()) {
                for (auto it = block.begin(); !it.atEnd(); ++it) {
                    const QTextFragment frag = it.fragment();
                    if (!frag.isValid()) {
                        continue;
                    }
                    const QTextCharFormat existingFmt = frag.charFormat();
                    if (!existingFmt.hasProperty(kKindFormatProperty)) {
                        continue;
                    }
                    const auto kind = static_cast<ChunkKind>(existingFmt.intProperty(kKindFormatProperty));
                    if (kind == ChunkKind::Stdout) {
                        continue;
                    }
                    spans.append({frag.position(), frag.length(), kind});
                }
            }
            if (!spans.isEmpty()) {
                QTextCursor editCursor(doc);
                editCursor.beginEditBlock();
                for (const FormatSpan& span : spans) {
                    editCursor.setPosition(span.start);
                    editCursor.setPosition(span.start + span.length, QTextCursor::KeepAnchor);
                    QTextCharFormat updatedFmt;
                    updatedFmt.setForeground(colorForKind(span.kind));
                    editCursor.mergeCharFormat(updatedFmt);
                }
                editCursor.endEditBlock();
            }
        }
    }
}

TerminalTheme TerminalWorkspace::terminalTheme() const {
    return m_theme;
}

void TerminalWorkspace::setTerminalTheme(TerminalTheme theme) {
    if (m_theme == theme) {
        return;
    }
    m_theme = theme;
    applyTheme();
}

QColor TerminalWorkspace::terminalBackgroundColor() const {
    return m_outputView ? m_outputView->palette().color(QPalette::Base) : QColor();
}

int TerminalWorkspace::blockCount() const {
    return m_outputView ? m_outputView->blockCount() : 0;
}

QStringList TerminalWorkspace::commandHistory() const {
    return m_history;
}

QString TerminalWorkspace::currentInputText() const {
    return m_inputEdit ? m_inputEdit->text() : QString();
}

void TerminalWorkspace::appendOutput(const QString& text, const QString& kind) {
    if (text.isEmpty()) {
        return;
    }
    const QString normalized = normalizeLineEndings(text);
    const ChunkKind chunkKind = parseChunkKind(kind);

    if (!m_pendingChunks.isEmpty() && m_pendingChunks.last().kind == chunkKind) {
        m_pendingChunks.last().text.append(normalized);
    } else {
        m_pendingChunks.append({normalized, chunkKind});
    }
    m_pendingLineCount += normalized.count(QLatin1Char('\n'));

    if (m_flushTimer && !m_flushTimer->isActive()) {
        m_flushTimer->start();
    }
}

void TerminalWorkspace::flushOutputNow() {
    if (m_flushTimer && m_flushTimer->isActive()) {
        m_flushTimer->stop();
    }
    if (!m_outputView || m_pendingChunks.isEmpty()) {
        return;
    }

    QList<PendingChunk> batch = std::move(m_pendingChunks);
    m_pendingChunks.clear();
    int totalLines = m_pendingLineCount;
    m_pendingLineCount = 0;

    // Trim leading lines if a single burst exceeded kMaxOutputBlocks so we never
    // stall the GUI laying out blocks that will immediately be evicted.
    if (totalLines > kMaxOutputBlocks) {
        int toDrop = totalLines - kMaxOutputBlocks;
        while (!batch.isEmpty() && toDrop > 0) {
            PendingChunk& head = batch.first();
            const int chunkLines = head.text.count(QLatin1Char('\n'));
            if (chunkLines <= toDrop) {
                toDrop -= chunkLines;
                batch.removeFirst();
            } else {
                qsizetype pos = -1;
                for (int i = 0; i < toDrop; ++i) {
                    pos = head.text.indexOf(QLatin1Char('\n'), pos + 1);
                    if (pos < 0) {
                        break;
                    }
                }
                if (pos >= 0) {
                    head.text = head.text.mid(pos + 1);
                }
                toDrop = 0;
            }
        }
    }

    if (batch.isEmpty()) {
        return;
    }

    QScrollBar* sb = m_outputView->verticalScrollBar();
    const bool atBottom = !sb || (sb->value() >= sb->maximum() - 4);

    QTextCursor cursor(m_outputView->document());
    cursor.movePosition(QTextCursor::End);
    cursor.beginEditBlock();
    for (const PendingChunk& chunk : batch) {
        if (chunk.text.isEmpty()) {
            continue;
        }
        QTextCharFormat fmt;
        fmt.setProperty(kKindFormatProperty, static_cast<int>(chunk.kind));
        if (chunk.kind != ChunkKind::Stdout) {
            fmt.setForeground(colorForKind(chunk.kind));
        }
        cursor.insertText(chunk.text, fmt);
    }
    cursor.endEditBlock();

    if (atBottom && sb) {
        sb->setValue(sb->maximum());
    }
}

void TerminalWorkspace::submitCommand(const QString& cmd) {
    const QString trimmed = cmd.trimmed();
    if (trimmed.isEmpty()) {
        return;
    }

    if (m_history.isEmpty() || m_history.last() != trimmed) {
        m_history.append(trimmed);
        while (m_history.size() > kMaxHistoryEntries) {
            m_history.removeFirst();
        }
    }
    m_historyIndex = m_history.size();
    m_historyDraft.clear();

    if (m_inputEdit) {
        m_inputEdit->clear();
    }

    const QString ts = QDateTime::currentDateTime().toString(QStringLiteral("HH:mm:ss"));
    const QString host = m_beacon.hostname.isEmpty() ? m_beacon.id : m_beacon.hostname;
    appendOutput(QStringLiteral("[%1] %2> %3").arg(ts, host, trimmed), QStringLiteral("command"));

    if (!m_api || m_beacon.id.isEmpty()) {
        return;
    }

    const QString defaultShell =
        (!m_beacon.os.isEmpty() && !m_beacon.os.startsWith(QStringLiteral("win"), Qt::CaseInsensitive))
            ? QStringLiteral("/bin/sh")
            : QStringLiteral("cmd.exe");
    const QJsonObject payload{
        {QStringLiteral("command"), trimmed},
        {QStringLiteral("shell"), defaultShell},
    };

    QPointer<TerminalWorkspace> guard(this);
    m_api->postJson(
        QStringLiteral("/agents/%1/command").arg(m_beacon.id),
        payload,
        [guard](const QByteArray&, int status, const QString& err) {
            if (!guard) {
                return;
            }
            if (!err.isEmpty() || status < 200 || status >= 300) {
                const QString reason = err.isEmpty() ? tr("HTTP %1").arg(status) : err;
                guard->appendOutput(tr("[错误] 命令下发失败: %1").arg(reason), QStringLiteral("error"));
            }
        });
}

void TerminalWorkspace::navigateHistoryUp() {
    if (!m_inputEdit || m_history.isEmpty()) {
        return;
    }
    if (m_historyIndex >= m_history.size()) {
        m_historyDraft = m_inputEdit->text();
        m_historyIndex = m_history.size() - 1;
    } else if (m_historyIndex > 0) {
        --m_historyIndex;
    }
    m_inputEdit->setText(m_history.at(m_historyIndex));
    m_inputEdit->end(false);
}

void TerminalWorkspace::navigateHistoryDown() {
    if (!m_inputEdit || m_history.isEmpty()) {
        return;
    }
    if (m_historyIndex >= m_history.size()) {
        return;
    }
    ++m_historyIndex;
    if (m_historyIndex >= m_history.size()) {
        m_historyIndex = m_history.size();
        m_inputEdit->setText(m_historyDraft);
    } else {
        m_inputEdit->setText(m_history.at(m_historyIndex));
    }
    m_inputEdit->end(false);
}

void TerminalWorkspace::clearOutput() {
    if (m_flushTimer && m_flushTimer->isActive()) {
        m_flushTimer->stop();
    }
    m_pendingChunks.clear();
    m_pendingLineCount = 0;
    if (m_outputView) {
        m_outputView->clear();
    }
}

bool TerminalWorkspace::exportLogToFile(const QString& filePath, QString* errorOut) {
    if (filePath.isEmpty()) {
        if (errorOut) {
            *errorOut = tr("文件路径为空");
        }
        return false;
    }
    flushOutputNow();
    QFile file(filePath);
    if (!file.open(QIODevice::WriteOnly | QIODevice::Truncate | QIODevice::Text)) {
        if (errorOut) {
            *errorOut = file.errorString();
        }
        return false;
    }
    const QByteArray utf8 = m_outputView ? m_outputView->toPlainText().toUtf8() : QByteArray();
    if (file.write(utf8) != utf8.size()) {
        if (errorOut) {
            *errorOut = file.errorString();
        }
        return false;
    }
    return true;
}

void TerminalWorkspace::exportLog() {
    const QString host = m_beacon.hostname.isEmpty() ? m_beacon.id : m_beacon.hostname;
    const QString stamp = QDateTime::currentDateTime().toString(QStringLiteral("yyyyMMdd-HHmmss"));
    const QString suggestedName = QStringLiteral("sovereign-%1-%2.log").arg(host, stamp);

    const QString path = QFileDialog::getSaveFileName(
        this,
        tr("导出终端日志"),
        suggestedName,
        tr("日志文件 (*.log *.txt);;所有文件 (*)"));
    if (path.isEmpty()) {
        return;
    }

    QString err;
    if (!exportLogToFile(path, &err)) {
        QMessageBox::warning(this, tr("导出失败"), tr("无法保存终端日志: %1").arg(err));
        return;
    }
    appendOutput(tr("[系统] 日志已导出至 %1").arg(path), QStringLiteral("muted"));
}

void TerminalWorkspace::toggleSearchBar() {
    if (!m_searchBar || !m_searchToggleBtn) {
        return;
    }
    const bool showBar = m_searchBar->isHidden();
    m_searchBar->setVisible(showBar);
    m_searchToggleBtn->setChecked(showBar);
    if (showBar && m_searchEdit) {
        m_searchEdit->setFocus();
        m_searchEdit->selectAll();
    } else if (m_inputEdit) {
        m_inputEdit->setFocus();
    }
}

void TerminalWorkspace::findNext() {
    findText(false);
}

void TerminalWorkspace::findPrevious() {
    findText(true);
}

void TerminalWorkspace::findText(bool backward) {
    if (!m_outputView || !m_searchEdit) {
        return;
    }
    const QString needle = m_searchEdit->text();
    if (needle.isEmpty()) {
        if (m_searchStatusLabel) {
            m_searchStatusLabel->clear();
        }
        return;
    }

    QTextDocument::FindFlags flags;
    if (backward) {
        flags |= QTextDocument::FindBackward;
    }

    bool found = m_outputView->find(needle, flags);
    if (!found) {
        QTextCursor wrapCursor = m_outputView->textCursor();
        wrapCursor.movePosition(backward ? QTextCursor::End : QTextCursor::Start);
        m_outputView->setTextCursor(wrapCursor);
        found = m_outputView->find(needle, flags);
    }

    if (m_searchStatusLabel) {
        m_searchStatusLabel->setText(found ? QString() : tr("未找到匹配"));
    }
}

bool TerminalWorkspace::eventFilter(QObject* watched, QEvent* event) {
    if (watched == m_inputEdit && event->type() == QEvent::KeyPress) {
        auto* ke = static_cast<QKeyEvent*>(event);
        const bool popupVisible =
            m_completer && m_completer->popup() && m_completer->popup()->isVisible();
        if (ke->key() == Qt::Key_Tab && m_completer) {
            if (popupVisible) {
                const QModelIndex idx = m_completer->popup()->currentIndex();
                const QString completion = idx.isValid()
                    ? idx.data(m_completer->completionRole()).toString()
                    : m_completer->currentCompletion();
                if (!completion.isEmpty()) {
                    m_inputEdit->setText(completion);
                }
                m_completer->popup()->hide();
            } else {
                m_completer->setCompletionPrefix(m_inputEdit->text());
                const int count = m_completer->completionCount();
                if (count == 1) {
                    m_inputEdit->setText(m_completer->currentCompletion());
                } else if (count > 1) {
                    m_completer->complete();
                    if (m_completer->popup() && m_completer->completionModel() &&
                        m_completer->completionModel()->rowCount() > 0) {
                        m_completer->popup()->setCurrentIndex(
                            m_completer->completionModel()->index(0, 0));
                    }
                }
            }
            return true;
        }
        if (!popupVisible) {
            if (ke->key() == Qt::Key_Up) {
                navigateHistoryUp();
                return true;
            }
            if (ke->key() == Qt::Key_Down) {
                navigateHistoryDown();
                return true;
            }
        }
    } else if (watched == m_searchEdit && event->type() == QEvent::KeyPress) {
        auto* ke = static_cast<QKeyEvent*>(event);
        if (ke->key() == Qt::Key_Escape) {
            m_searchBar->hide();
            m_searchToggleBtn->setChecked(false);
            if (m_inputEdit) {
                m_inputEdit->setFocus();
            }
            return true;
        }
        if ((ke->key() == Qt::Key_Return || ke->key() == Qt::Key_Enter) &&
            (ke->modifiers() & Qt::ShiftModifier)) {
            findPrevious();
            return true;
        }
    }
    return QWidget::eventFilter(watched, event);
}

void TerminalWorkspace::onTaskUpdated(const core::Task& task) {
    if (task.beaconId != m_beacon.id) {
        return;
    }

    if (m_lastTaskOutput.size() > kMaxTrackedTasks) {
        m_lastTaskOutput.clear();
        m_lastTaskStatus.clear();
        m_streamedTaskIds.clear();
    }

    const bool hasId = !task.id.isEmpty();
    const bool isError = isErrorTaskStatus(task.status);
    const QString kind = isError ? QStringLiteral("error") : QStringLiteral("stdout");

    if (!task.output.isEmpty()) {
        if (hasId) {
            const QString prevOutput = m_lastTaskOutput.value(task.id);
            if (task.output != prevOutput) {
                if (!prevOutput.isEmpty() && task.output.startsWith(prevOutput)) {
                    QString delta = task.output.mid(prevOutput.size());
                    if (!prevOutput.endsWith(QLatin1Char('\n')) &&
                        !prevOutput.endsWith(QLatin1Char('\r'))) {
                        if (delta.startsWith(QStringLiteral("\r\n"))) {
                            delta.remove(0, 2);
                        } else if (delta.startsWith(QLatin1Char('\n')) ||
                                   delta.startsWith(QLatin1Char('\r'))) {
                            delta.remove(0, 1);
                        }
                    }
                    if (!delta.isEmpty()) {
                        appendOutput(delta, kind);
                    }
                } else {
                    appendOutput(task.output, kind);
                }
                m_lastTaskOutput.insert(task.id, task.output);
            }
        } else {
            appendOutput(task.output, kind);
        }
    }

    const QString prevStatus = hasId ? m_lastTaskStatus.value(task.id) : QString();
    if (!task.status.isEmpty() && (!hasId || task.status != prevStatus)) {
        if (hasId) {
            m_lastTaskStatus.insert(task.id, task.status);
        }
        if (isError) {
            const QString label = hasId ? task.id : QStringLiteral("-");
            appendOutput(tr("[任务 #%1] 状态: %2").arg(label, task.status), QStringLiteral("error"));
        } else if (isCompletedTaskStatus(task.status) && task.output.isEmpty() &&
                   !(hasId && m_streamedTaskIds.contains(task.id))) {
            const QString label = hasId ? task.id : QStringLiteral("-");
            appendOutput(tr("[任务 #%1] 已完成").arg(label), QStringLiteral("success"));
        }
    }
}

void TerminalWorkspace::onBeaconOutputChunk(const QString& beaconId,
                                            const QString& taskId,
                                            const QString& chunk,
                                            const QString& streamKind) {
    if (beaconId != m_beacon.id || chunk.isEmpty()) {
        return;
    }
    if (!taskId.isEmpty()) {
        if (m_streamedTaskIds.size() > kMaxTrackedTasks) {
            m_streamedTaskIds.clear();
        }
        m_streamedTaskIds.insert(taskId);
    }
    appendOutput(chunk, streamKind.isEmpty() ? QStringLiteral("stdout") : streamKind);
}

void TerminalWorkspace::onBeaconUpserted(const core::Beacon& beacon) {
    if (beacon.id == m_beacon.id) {
        m_beacon = beacon;
        updateBeaconBadge();
    }
}

} // namespace sovereign::ui
