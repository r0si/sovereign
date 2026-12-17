#include "ui/theme/pill_delegate.h"

#include <QApplication>
#include <QFontMetricsF>
#include <QPainter>
#include <QStyle>
#include <QVariant>

#include "ui/theme/theme_tokens.h"

namespace sovereign::theme {

PillStyle pillStyle(PillKind kind) {
    switch (kind) {
    case PillKind::Online:
        return {Tokens::pillOnlineBg, Tokens::pillOnlineFg};
    case PillKind::Sleep:
        return {Tokens::pillSleepBg, Tokens::pillSleepFg};
    case PillKind::Offline:
        return {Tokens::pillOfflineBg, Tokens::pillOfflineFg};
    case PillKind::Elevated:
        return {Tokens::pillElevatedBg, Tokens::pillElevatedFg};
    case PillKind::Neutral:
    default:
        return {Tokens::pillNeutralBg, Tokens::pillNeutralFg};
    }
}

PillDelegate::PillDelegate(QObject* parent)
    : QStyledItemDelegate(parent) {}

void PillDelegate::paint(QPainter* painter, const QStyleOptionViewItem& option,
                         const QModelIndex& index) const {
    QStyleOptionViewItem opt(option);
    initStyleOption(&opt, index);
    opt.text.clear();

    QStyle* widgetStyle = opt.widget ? opt.widget->style() : QApplication::style();
    if (widgetStyle != nullptr) {
        widgetStyle->drawPrimitive(QStyle::PE_PanelItemViewItem, &opt, painter, opt.widget);
    }

    painter->save();
    painter->setRenderHint(QPainter::Antialiasing, true);
    painter->setRenderHint(QPainter::TextAntialiasing, true);

    const QString text = index.data(Qt::DisplayRole).toString();
    if (text.isEmpty()) {
        painter->restore();
        return;
    }

    PillKind kind = PillKind::Neutral;
    const QVariant kindVar = index.data(Qt::UserRole + 1);
    if (kindVar.isValid() && kindVar.canConvert<PillKind>()) {
        kind = kindVar.value<PillKind>();
    }

    const PillStyle style = pillStyle(kind);

    QFont pillFont = opt.font;
    pillFont.setWeight(QFont::Medium);
    painter->setFont(pillFont);

    const QFontMetricsF fm(pillFont);
    const qreal maxPillWidth = qMax<qreal>(0.0, opt.rect.width() - 8.0);
    const qreal desiredWidth = fm.horizontalAdvance(text) + 16.0;
    const qreal pillWidth = qMin(maxPillWidth, desiredWidth);
    const qreal maxPillHeight = qMax<qreal>(0.0, opt.rect.height() - 6.0);
    const qreal pillHeight = qMin(maxPillHeight, fm.height() + 6.0);

    if (pillWidth <= 2.0 || pillHeight <= 2.0) {
        painter->restore();
        return;
    }

    const QRectF bounds(opt.rect);
    const QRectF pillRect(
        bounds.center().x() - pillWidth / 2.0,
        bounds.center().y() - pillHeight / 2.0,
        pillWidth,
        pillHeight);

    painter->setPen(QPen(QColor(style.fg.red(), style.fg.green(), style.fg.blue(), 48), 1.0));
    painter->setBrush(style.bg);
    painter->drawRoundedRect(pillRect.adjusted(0.5, 0.5, -0.5, -0.5), Tokens::radiusPill, Tokens::radiusPill);

    const QString elided = fm.elidedText(text, Qt::ElideRight, qMax<qreal>(0.0, pillWidth - 10.0));
    painter->setPen(style.fg);
    painter->drawText(pillRect, Qt::AlignCenter, elided);

    painter->restore();
}

QSize PillDelegate::sizeHint(const QStyleOptionViewItem& option,
                             const QModelIndex& index) const {
    const QString text = index.data(Qt::DisplayRole).toString();
    QFont pillFont = option.font;
    pillFont.setWeight(QFont::Medium);
    const QFontMetrics fm(pillFont);
    return QSize(fm.horizontalAdvance(text) + 28, qMax(24, fm.height() + 12));
}

}  // namespace sovereign::theme
