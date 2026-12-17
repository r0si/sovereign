#pragma once

#include <QColor>
#include <QMetaType>
#include <QStyledItemDelegate>

namespace sovereign::theme {

enum class PillKind {
    Online,
    Sleep,
    Offline,
    Elevated,
    Neutral,
};

struct PillStyle {
    QColor bg;
    QColor fg;
};

PillStyle pillStyle(PillKind kind);

class PillDelegate : public QStyledItemDelegate {
    Q_OBJECT

public:
    explicit PillDelegate(QObject* parent = nullptr);

    void paint(QPainter* painter, const QStyleOptionViewItem& option,
               const QModelIndex& index) const override;
    QSize sizeHint(const QStyleOptionViewItem& option,
                   const QModelIndex& index) const override;
};

}  // namespace sovereign::theme

Q_DECLARE_METATYPE(sovereign::theme::PillKind)
