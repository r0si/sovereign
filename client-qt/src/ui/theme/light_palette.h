#pragma once

#include <QPalette>

class QApplication;

namespace sovereign::theme {

QPalette buildLightPalette();
void applyLightTheme(QApplication& app);

}  // namespace sovereign::theme
