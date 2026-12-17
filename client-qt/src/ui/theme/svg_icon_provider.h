#pragma once

#include <QColor>
#include <QIcon>
#include <QString>

namespace sovereign::theme {

QIcon svgIcon(const QString& name, const QColor& color, int sizePx = 18);

}  // namespace sovereign::theme
