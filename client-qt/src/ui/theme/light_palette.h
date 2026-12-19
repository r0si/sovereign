#pragma once

#include <QPalette>

class QApplication;

namespace zshell::theme {

QPalette buildLightPalette();
void applyLightTheme(QApplication& app);

}  // namespace zshell::theme
