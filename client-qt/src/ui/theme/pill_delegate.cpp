#include "ui/theme/pill_delegate.h"

#include <QApplication>
#include <QFontMetricsF>
#include <QPainter>
#include <QStyle>
#include <QVariant>

#include "ui/theme/theme_tokens.h"

namespace zshell::theme {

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
    const qreal dotDiameter = 6.0;
    const qreal dotGap = 6.0;
    const qreal horizontalPadding = 9.0;
    const qreal desiredWidth = fm.horizontalAdvance(text) + horizontalPadding * 2.0 + dotDiameter + dotGap;
    const qreal pillWidth = qMin(maxPillWidth, desiredWidth);
    const qreal maxPillHeight = qMax<qreal>(0.0, opt.rect.height() - 6.0);
    const qreal pillHeight = qMin(maxPillHeight, fm.height() + 7.0);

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

    const qreal radius = pillHeight / 2.0;
    painter->setPen(QPen(QColor(style.fg.red(), style.fg.green(), style.fg.blue(), 64), 1.0));
    painter->setBrush(style.bg);
    painter->drawRoundedRect(pillRect.adjusted(0.5, 0.5, -0.5, -0.5), radius, radius);

    const bool showDot = pillWidth >= (horizontalPadding * 2.0 + dotDiameter + dotGap + 18.0);
    qreal textLeft = pillRect.left() + horizontalPadding;
    qreal textRight = pillRect.right() - horizontalPadding;
    if (showDot) {
        const QPointF dotCenter(pillRect.left() + horizontalPadding + dotDiameter / 2.0, pillRect.center().y());
        painter->setPen(Qt::NoPen);
        painter->setBrush(style.fg);
        painter->drawEllipse(dotCenter, dotDiameter / 2.0, dotDiameter / 2.0);
        textLeft += dotDiameter + dotGap;
    }

    const QString elided = fm.elidedText(text, Qt::ElideRight, qMax<qreal>(0.0, textRight - textLeft));
    painter->setPen(style.fg);
    painter->drawText(QRectF(textLeft, pillRect.top(), qMax<qreal>(0.0, textRight - textLeft), pillRect.height()),
                      Qt::AlignVCenter | Qt::AlignLeft, elided);

    painter->restore();
}

QSize PillDelegate::sizeHint(const QStyleOptionViewItem& option,
                             const QModelIndex& index) const {
    const QString text = index.data(Qt::DisplayRole).toString();
    QFont pillFont = option.font;
    pillFont.setWeight(QFont::Medium);
    const QFontMetrics fm(pillFont);
    return QSize(fm.horizontalAdvance(text) + 38, qMax(24, fm.height() + 12));
}

}  // namespace zshell::theme
