#include "ui/dialogs/command_palette.h"

#include "ui/theme/svg_icon_provider.h"
#include "ui/theme/theme_tokens.h"

#include <QAbstractItemView>
#include <QApplication>
#include <QEvent>
#include <QFrame>
#include <QGuiApplication>
#include <QHBoxLayout>
#include <QKeyEvent>
#include <QLabel>
#include <QLineEdit>
#include <QListWidget>
#include <QPainter>
#include <QRegularExpression>
#include <QScreen>
#include <QShowEvent>
#include <QStyledItemDelegate>
#include <QVBoxLayout>

#include <algorithm>

namespace sovereign::ui {
namespace {

constexpr int kEntryIdRole = Qt::UserRole;
constexpr int kSubtitleRole = Qt::UserRole + 1;
constexpr int kCategoryRole = Qt::UserRole + 2;

class PaletteItemDelegate : public QStyledItemDelegate {
public:
    explicit PaletteItemDelegate(QObject* parent = nullptr) : QStyledItemDelegate(parent) {}

    QSize sizeHint(const QStyleOptionViewItem& option, const QModelIndex& index) const override {
        Q_UNUSED(option);
        const QString subtitle = index.data(kSubtitleRole).toString();
        return QSize(0, subtitle.isEmpty() ? 38 : 50);
    }

    void paint(QPainter* painter, const QStyleOptionViewItem& option, const QModelIndex& index) const override {
        painter->save();
        painter->setRenderHint(QPainter::Antialiasing, true);

        const QRect rect = option.rect.adjusted(4, 2, -4, -2);
        const bool selected = option.state.testFlag(QStyle::State_Selected);
        const bool hovered = option.state.testFlag(QStyle::State_MouseOver);

        if (selected) {
            painter->setPen(QPen(QColor(0xBF, 0xDB, 0xFE), 1.0));
            painter->setBrush(theme::Tokens::accentSelectedBg);
            painter->drawRoundedRect(rect, 4.0, 4.0);
        } else if (hovered) {
            painter->setPen(Qt::NoPen);
            painter->setBrush(theme::Tokens::bgCanvas);
            painter->drawRoundedRect(rect, 4.0, 4.0);
        }

        const QString title = index.data(Qt::DisplayRole).toString();
        const QString subtitle = index.data(kSubtitleRole).toString();
        const QString category = index.data(kCategoryRole).toString();

        int rightReserved = 12;
        if (!category.isEmpty()) {
            QFont badgeFont = option.font;
            badgeFont.setPointSizeF(8.0);
            badgeFont.setWeight(QFont::Medium);
            const QFontMetrics badgeFm(badgeFont);
            const int badgeW = badgeFm.horizontalAdvance(category) + 14;
            const int badgeH = 20;
            const QRect badgeRect(rect.right() - badgeW - 10,
                                  rect.center().y() - badgeH / 2,
                                  badgeW,
                                  badgeH);
            painter->setFont(badgeFont);
            painter->setPen(Qt::NoPen);
            painter->setBrush(selected ? theme::Tokens::bgSurface : theme::Tokens::pillNeutralBg);
            painter->drawRoundedRect(badgeRect, 4.0, 4.0);
            painter->setPen(selected ? theme::Tokens::accent : theme::Tokens::pillNeutralFg);
            painter->drawText(badgeRect, Qt::AlignCenter, category);
            rightReserved = badgeW + 20;
        }

        const QRect textArea = rect.adjusted(12, 6, -rightReserved, -6);

        QFont titleFont = option.font;
        titleFont.setWeight(QFont::DemiBold);
        painter->setFont(titleFont);
        painter->setPen(selected ? theme::Tokens::accent : theme::Tokens::textPrimary);

        if (subtitle.isEmpty()) {
            painter->drawText(textArea, Qt::AlignVCenter | Qt::AlignLeft,
                              painter->fontMetrics().elidedText(title, Qt::ElideRight, textArea.width()));
        } else {
            const QRect titleRect(textArea.left(), textArea.top(), textArea.width(), 19);
            painter->drawText(titleRect, Qt::AlignVCenter | Qt::AlignLeft,
                              painter->fontMetrics().elidedText(title, Qt::ElideRight, titleRect.width()));

            QFont subFont = option.font;
            subFont.setPointSizeF(8.5);
            painter->setFont(subFont);
            painter->setPen(theme::Tokens::textMuted);
            const QRect subRect(textArea.left(), titleRect.bottom() + 1, textArea.width(), 17);
            painter->drawText(subRect, Qt::AlignVCenter | Qt::AlignLeft,
                              painter->fontMetrics().elidedText(subtitle, Qt::ElideRight, subRect.width()));
        }

        painter->restore();
    }
};

} // namespace

CommandPalette::CommandPalette(QWidget* parent)
    : QDialog(parent, Qt::Dialog | Qt::FramelessWindowHint) {
    setObjectName(QStringLiteral("commandPaletteDialog"));
    setModal(true);
    setFixedWidth(560);
    setMinimumHeight(180);
    setMaximumHeight(420);

    setStyleSheet(QStringLiteral(
        "#commandPaletteDialog { background-color: #FFFFFF; }"
        "#paletteContainer { background-color: #FFFFFF; border: 1px solid #D1D5DB; border-radius: 6px; }"
        "#paletteSearchEdit { border: none; background: transparent; padding: 6px 4px; color: #111827; }"
        "#paletteList { border: none; border-top: 1px solid #E5E7EB; background-color: #FFFFFF; padding: 4px; }"));

    auto* outerLayout = new QVBoxLayout(this);
    outerLayout->setContentsMargins(0, 0, 0, 0);

    auto* container = new QFrame(this);
    container->setObjectName(QStringLiteral("paletteContainer"));
    outerLayout->addWidget(container);

    auto* layout = new QVBoxLayout(container);
    layout->setContentsMargins(0, 0, 0, 0);
    layout->setSpacing(0);

    auto* searchRow = new QHBoxLayout();
    searchRow->setContentsMargins(12, 8, 12, 8);
    searchRow->setSpacing(8);

    auto* searchIcon = new QLabel(container);
    searchIcon->setPixmap(theme::svgIcon(QStringLiteral("search"), theme::Tokens::textMuted, 16).pixmap(16, 16));
    searchRow->addWidget(searchIcon);

    m_searchEdit = new QLineEdit(container);
    m_searchEdit->setObjectName(QStringLiteral("paletteSearchEdit"));
    m_searchEdit->setPlaceholderText(tr("搜索 Beacon、工作域或快捷操作..."));
    m_searchEdit->installEventFilter(this);
    searchRow->addWidget(m_searchEdit, 1);

    auto* escHint = new QLabel(QStringLiteral("ESC"), container);
    escHint->setProperty("role", QStringLiteral("muted"));
    QFont hintFont = theme::Tokens::monoFont(8.0);
    escHint->setFont(hintFont);
    escHint->setStyleSheet(QStringLiteral(
        "background-color: #F3F4F6; color: #6B7280; border: 1px solid #E5E7EB;"
        "border-radius: 4px; padding: 2px 6px;"));
    searchRow->addWidget(escHint);

    layout->addLayout(searchRow);

    m_listWidget = new QListWidget(container);
    m_listWidget->setObjectName(QStringLiteral("paletteList"));
    m_listWidget->setUniformItemSizes(false);
    m_listWidget->setSelectionMode(QAbstractItemView::SingleSelection);
    m_listWidget->setHorizontalScrollBarPolicy(Qt::ScrollBarAlwaysOff);
    m_listWidget->setItemDelegate(new PaletteItemDelegate(m_listWidget));
    layout->addWidget(m_listWidget, 1);

    connect(m_searchEdit, &QLineEdit::textChanged, this, &CommandPalette::onQueryChanged);
    connect(m_listWidget, &QListWidget::itemClicked, this, &CommandPalette::onItemActivated);
}

void CommandPalette::setEntries(const QList<PaletteEntry>& entries) {
    m_entries = entries;
    rebuildList(m_searchEdit ? m_searchEdit->text() : QString());
}

QList<PaletteEntry> CommandPalette::filterEntries(const QString& query) const {
    const QString trimmed = query.trimmed();
    if (trimmed.isEmpty()) {
        return m_entries;
    }

    const QStringList terms = trimmed.split(QRegularExpression(QStringLiteral("\\s+")), Qt::SkipEmptyParts);
    struct ScoredEntry {
        PaletteEntry entry;
        int score = 0;
        int originalIndex = 0;
    };

    QList<ScoredEntry> scored;
    for (int i = 0; i < m_entries.size(); ++i) {
        const PaletteEntry& entry = m_entries.at(i);
        bool allMatch = true;
        int score = 0;

        for (const QString& term : terms) {
            const bool inTitle = entry.title.contains(term, Qt::CaseInsensitive);
            const bool inSubtitle = entry.subtitle.contains(term, Qt::CaseInsensitive);
            const bool inCategory = entry.category.contains(term, Qt::CaseInsensitive);
            if (!inTitle && !inSubtitle && !inCategory) {
                allMatch = false;
                break;
            }
            if (entry.title.startsWith(term, Qt::CaseInsensitive)) {
                score += 100;
            } else if (inTitle) {
                score += 60;
            } else if (inCategory) {
                score += 30;
            } else if (inSubtitle) {
                score += 15;
            }
        }

        if (allMatch) {
            scored.append({entry, score, i});
        }
    }

    std::stable_sort(scored.begin(), scored.end(), [](const ScoredEntry& a, const ScoredEntry& b) {
        if (a.score != b.score) {
            return a.score > b.score;
        }
        return a.originalIndex < b.originalIndex;
    });

    QList<PaletteEntry> result;
    result.reserve(scored.size());
    for (const ScoredEntry& item : scored) {
        result.append(item.entry);
    }
    return result;
}

void CommandPalette::openCentered() {
    m_activated = false;
    m_searchEdit->clear();
    rebuildList(QString());
    resize(560, 360);
    centerOnParentOrScreen();
    show();
    raise();
    activateWindow();
    m_searchEdit->setFocus();
}

bool CommandPalette::eventFilter(QObject* watched, QEvent* event) {
    if (watched == m_searchEdit && event->type() == QEvent::KeyPress) {
        auto* keyEvent = static_cast<QKeyEvent*>(event);
        const int key = keyEvent->key();
        if (key == Qt::Key_Down) {
            const int count = m_listWidget->count();
            if (count > 0) {
                const int nextRow = qMin(m_listWidget->currentRow() + 1, count - 1);
                m_listWidget->setCurrentRow(nextRow < 0 ? 0 : nextRow);
            }
            return true;
        }
        if (key == Qt::Key_Up) {
            const int count = m_listWidget->count();
            if (count > 0) {
                const int prevRow = qMax(m_listWidget->currentRow() - 1, 0);
                m_listWidget->setCurrentRow(prevRow);
            }
            return true;
        }
        if (key == Qt::Key_Return || key == Qt::Key_Enter) {
            activateCurrentItem();
            return true;
        }
        if (key == Qt::Key_Escape) {
            reject();
            return true;
        }
    }
    return QDialog::eventFilter(watched, event);
}

void CommandPalette::showEvent(QShowEvent* event) {
    QDialog::showEvent(event);
    m_activated = false;
    centerOnParentOrScreen();
    if (m_searchEdit) {
        m_searchEdit->setFocus();
    }
}

void CommandPalette::onQueryChanged(const QString& text) {
    rebuildList(text);
}

void CommandPalette::onItemActivated(QListWidgetItem* item) {
    if (m_activated || !item) {
        return;
    }
    const QString id = item->data(kEntryIdRole).toString();
    if (id.isEmpty()) {
        return;
    }
    m_activated = true;
    emit entryActivated(id);
    accept();
}

void CommandPalette::rebuildList(const QString& query) {
    m_listWidget->clear();
    const QList<PaletteEntry> filtered = filterEntries(query);
    for (const PaletteEntry& entry : filtered) {
        auto* item = new QListWidgetItem(entry.title, m_listWidget);
        item->setData(kEntryIdRole, entry.id);
        item->setData(kSubtitleRole, entry.subtitle);
        item->setData(kCategoryRole, entry.category);
    }
    if (m_listWidget->count() > 0) {
        m_listWidget->setCurrentRow(0);
    }
}

void CommandPalette::activateCurrentItem() {
    QListWidgetItem* item = m_listWidget->currentItem();
    if (!item && m_listWidget->count() > 0) {
        item = m_listWidget->item(0);
    }
    onItemActivated(item);
}

void CommandPalette::centerOnParentOrScreen() {
    QRect anchorRect;
    if (QWidget* parent = parentWidget()) {
        anchorRect = parent->frameGeometry();
    } else if (QScreen* screen = QGuiApplication::primaryScreen()) {
        anchorRect = screen->availableGeometry();
    } else {
        return;
    }
    const int x = anchorRect.center().x() - width() / 2;
    const int y = anchorRect.top() + qMax(48, (anchorRect.height() - height()) / 4);
    move(x, y);
}

} // namespace sovereign::ui
