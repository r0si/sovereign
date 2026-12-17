#include "ui/dialogs/command_palette.h"

#include "ui/theme/svg_icon_provider.h"
#include "ui/theme/theme_tokens.h"

#include <QAbstractItemView>
#include <QApplication>
#include <QEvent>
#include <QFrame>
#include <QGraphicsDropShadowEffect>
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
        return QSize(0, subtitle.isEmpty() ? 40 : 52);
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
            painter->drawRoundedRect(rect, 6.0, 6.0);
            painter->setPen(Qt::NoPen);
            painter->setBrush(theme::Tokens::accent);
            painter->drawRoundedRect(QRectF(rect.left() + 5.0, rect.top() + 9.0, 3.0, rect.height() - 18.0),
                                     1.5, 1.5);
        } else if (hovered) {
            painter->setPen(Qt::NoPen);
            painter->setBrush(theme::Tokens::bgCanvas);
            painter->drawRoundedRect(rect, 6.0, 6.0);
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

        const QRect textArea = rect.adjusted(16, 6, -rightReserved, -6);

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
    setMaximumHeight(440);
    setAttribute(Qt::WA_TranslucentBackground, true);

    setStyleSheet(QStringLiteral(
        "#commandPaletteDialog { background-color: transparent; }"
        "#paletteContainer { background-color: #FFFFFF; border: 1px solid #D1D5DB; border-radius: 10px; }"
        "#paletteSearchEdit { border: none; background: transparent; padding: 8px 4px; color: #111827; }"
        "#paletteList { border: none; border-top: 1px solid #E5E7EB; background-color: transparent; padding: 6px; outline: 0; }"
        "#paletteList::item { border: none; padding: 0; }"
        "#paletteFooter { background-color: #F9FAFB; border: none; border-top: 1px solid #E5E7EB;"
        " border-bottom-left-radius: 10px; border-bottom-right-radius: 10px; }"));

    auto* outerLayout = new QVBoxLayout(this);
    outerLayout->setContentsMargins(18, 18, 18, 18);

    auto* container = new QFrame(this);
    container->setObjectName(QStringLiteral("paletteContainer"));
    auto* shadow = new QGraphicsDropShadowEffect(container);
    shadow->setBlurRadius(36.0);
    shadow->setOffset(0.0, 10.0);
    shadow->setColor(QColor(17, 24, 39, 72));
    container->setGraphicsEffect(shadow);
    outerLayout->addWidget(container);

    auto* layout = new QVBoxLayout(container);
    layout->setContentsMargins(0, 0, 0, 0);
    layout->setSpacing(0);

    auto* searchRow = new QHBoxLayout();
    searchRow->setContentsMargins(14, 10, 14, 10);
    searchRow->setSpacing(10);

    auto* searchIcon = new QLabel(container);
    searchIcon->setPixmap(theme::svgIcon(QStringLiteral("search"), theme::Tokens::textMuted, 16).pixmap(16, 16));
    searchRow->addWidget(searchIcon);

    m_searchEdit = new QLineEdit(container);
    m_searchEdit->setObjectName(QStringLiteral("paletteSearchEdit"));
    m_searchEdit->setFont(theme::Tokens::uiFont(12.0));
    m_searchEdit->setPlaceholderText(tr("搜索 Beacon、工作域或快捷操作..."));
    m_searchEdit->installEventFilter(this);
    searchRow->addWidget(m_searchEdit, 1);

    auto* escHint = new QLabel(QStringLiteral("ESC"), container);
    escHint->setProperty("role", QStringLiteral("keycap"));
    QFont hintFont = theme::Tokens::monoFont(8.0);
    escHint->setFont(hintFont);
    searchRow->addWidget(escHint);

    layout->addLayout(searchRow);

    m_listWidget = new QListWidget(container);
    m_listWidget->setObjectName(QStringLiteral("paletteList"));
    m_listWidget->setUniformItemSizes(false);
    m_listWidget->setSelectionMode(QAbstractItemView::SingleSelection);
    m_listWidget->setHorizontalScrollBarPolicy(Qt::ScrollBarAlwaysOff);
    m_listWidget->setItemDelegate(new PaletteItemDelegate(m_listWidget));
    layout->addWidget(m_listWidget, 1);

    m_emptyLabel = new QLabel(tr("没有匹配的命令或资产"), container);
    m_emptyLabel->setObjectName(QStringLiteral("paletteEmptyLabel"));
    m_emptyLabel->setProperty("role", QStringLiteral("muted"));
    m_emptyLabel->setAlignment(Qt::AlignCenter);
    m_emptyLabel->setMinimumHeight(120);
    m_emptyLabel->hide();
    layout->addWidget(m_emptyLabel, 1);

    auto* footer = new QFrame(container);
    footer->setObjectName(QStringLiteral("paletteFooter"));
    auto* footerLayout = new QHBoxLayout(footer);
    footerLayout->setContentsMargins(14, 8, 14, 10);
    footerLayout->setSpacing(6);
    auto addHint = [footer, footerLayout](const QString& key, const QString& text) {
        auto* keyLbl = new QLabel(key, footer);
        keyLbl->setProperty("role", QStringLiteral("keycap"));
        keyLbl->setFont(theme::Tokens::monoFont(7.5));
        footerLayout->addWidget(keyLbl);
        auto* textLbl = new QLabel(text, footer);
        textLbl->setProperty("role", QStringLiteral("muted"));
        footerLayout->addWidget(textLbl);
    };
    addHint(QStringLiteral("↑↓"), tr("选择"));
    addHint(QStringLiteral("↵"), tr("打开"));
    addHint(QStringLiteral("ESC"), tr("关闭"));
    footerLayout->addStretch(1);
    layout->addWidget(footer);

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
    const bool empty = m_listWidget->count() == 0;
    m_listWidget->setVisible(!empty);
    if (m_emptyLabel) {
        m_emptyLabel->setVisible(empty);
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
