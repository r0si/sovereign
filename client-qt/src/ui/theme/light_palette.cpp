#include "ui/theme/light_palette.h"

#include <QApplication>
#include <QFile>
#include <QStyleFactory>

#include "ui/theme/theme_tokens.h"

static void ensureLightThemeResources() {
    Q_INIT_RESOURCE(resources);
}

namespace sovereign::theme {

QPalette buildLightPalette() {
    QPalette pal;
    pal.setColor(QPalette::Window, Tokens::bgCanvas);
    pal.setColor(QPalette::WindowText, Tokens::textPrimary);
    pal.setColor(QPalette::Base, Tokens::bgSurface);
    pal.setColor(QPalette::AlternateBase, Tokens::bgChrome);
    pal.setColor(QPalette::ToolTipBase, Tokens::bgSurface);
    pal.setColor(QPalette::ToolTipText, Tokens::textPrimary);
    pal.setColor(QPalette::Text, Tokens::textPrimary);
    pal.setColor(QPalette::Button, Tokens::bgSurface);
    pal.setColor(QPalette::ButtonText, Tokens::textPrimary);
    pal.setColor(QPalette::BrightText, Tokens::bgSurface);
    pal.setColor(QPalette::Link, Tokens::accent);
    pal.setColor(QPalette::LinkVisited, Tokens::accentHover);
    pal.setColor(QPalette::Highlight, Tokens::accent);
    pal.setColor(QPalette::HighlightedText, Tokens::bgSurface);
    pal.setColor(QPalette::PlaceholderText, Tokens::textMuted);
    pal.setColor(QPalette::Light, Tokens::bgSurface);
    pal.setColor(QPalette::Midlight, Tokens::bgChrome);
    pal.setColor(QPalette::Mid, Tokens::borderSubtle);
    pal.setColor(QPalette::Dark, Tokens::borderStrong);

    pal.setColor(QPalette::Disabled, QPalette::WindowText, Tokens::textMuted);
    pal.setColor(QPalette::Disabled, QPalette::Text, Tokens::textMuted);
    pal.setColor(QPalette::Disabled, QPalette::ButtonText, Tokens::textMuted);
    pal.setColor(QPalette::Disabled, QPalette::Highlight, Tokens::borderStrong);
    pal.setColor(QPalette::Disabled, QPalette::HighlightedText, Tokens::textMuted);
    return pal;
}

void applyLightTheme(QApplication& app) {
    ensureLightThemeResources();

    if (QStyle* fusion = QStyleFactory::create(QStringLiteral("Fusion"))) {
        app.setStyle(fusion);
    }
    app.setPalette(buildLightPalette());
    app.setFont(Tokens::uiFont(9.5));

    QFile qssFile(QStringLiteral(":/styles/light.qss"));
    if (qssFile.open(QIODevice::ReadOnly | QIODevice::Text)) {
        const QString qss = QString::fromUtf8(qssFile.readAll());
        app.setStyleSheet(qss);
    }
}

}  // namespace sovereign::theme
