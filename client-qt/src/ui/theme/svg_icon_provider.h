#pragma once

#include <QColor>
#include <QIcon>
#include <QString>

namespace zshell::theme {

QIcon svgIcon(const QString& name, const QColor& color, int sizePx = 18);

}  // namespace zshell::theme
