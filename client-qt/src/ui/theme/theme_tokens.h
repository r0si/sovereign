#pragma once

#include <QColor>
#include <QFont>
#include <QString>

namespace sovereign::theme {

struct Tokens {
    static inline const QColor bgCanvas{0xF7, 0xF8, 0xFA};          // #F7F8FA
    static inline const QColor bgSurface{0xFF, 0xFF, 0xFF};         // #FFFFFF
    static inline const QColor bgChrome{0xF1, 0xF3, 0xF6};          // #F1F3F6
    static inline const QColor borderSubtle{0xE5, 0xE7, 0xEB};      // #E5E7EB
    static inline const QColor borderStrong{0xD1, 0xD5, 0xDB};      // #D1D5DB
    static inline const QColor textPrimary{0x11, 0x18, 0x27};       // #111827
    static inline const QColor textSecondary{0x4B, 0x55, 0x63};     // #4B5563
    static inline const QColor textMuted{0x6B, 0x72, 0x80};         // #6B7280
    static inline const QColor accent{0x25, 0x63, 0xEB};            // #2563EB
    static inline const QColor accentHover{0x1D, 0x4E, 0xD8};       // #1D4ED8
    static inline const QColor accentSelectedBg{0xEF, 0xF6, 0xFF};  // #EFF6FF

    // Semantic pill tokens (4px radius)
    static inline const QColor pillOnlineBg{0xEC, 0xFD, 0xF5};      // #ECFDF5
    static inline const QColor pillOnlineFg{0x04, 0x78, 0x57};      // #047857
    static inline const QColor pillSleepBg{0xFF, 0xFB, 0xEB};       // #FFFBEB
    static inline const QColor pillSleepFg{0xB4, 0x53, 0x09};       // #B45309
    static inline const QColor pillOfflineBg{0xFE, 0xF2, 0xF2};     // #FEF2F2
    static inline const QColor pillOfflineFg{0xB9, 0x1C, 0x1C};     // #B91C1C
    static inline const QColor pillElevatedBg{0xEE, 0xF2, 0xFF};    // #EEF2FF
    static inline const QColor pillElevatedFg{0x43, 0x38, 0xCA};    // #4338CA
    static inline const QColor pillNeutralBg{0xF3, 0xF4, 0xF6};     // #F3F4F6
    static inline const QColor pillNeutralFg{0x37, 0x41, 0x51};     // #374151

    // Terminal paper defaults
    static inline const QColor terminalPaperBg{0xFA, 0xFA, 0xFA};   // #FAFAFA
    static inline const QColor terminalPaperFg{0x11, 0x18, 0x27};   // #111827
    static inline const QColor terminalSlateBg{0x1E, 0x24, 0x30};   // #1E2430

    static inline constexpr qreal radiusPill = 4.0;
    static inline constexpr int radiusCard = 6;
    static inline constexpr int radiusControl = 4;

    static QFont uiFont(qreal pointSize = 9.5);
    static QFont monoFont(qreal pointSize = 9.5);
};

inline QFont Tokens::uiFont(qreal pointSize) {
    QFont font;
    font.setFamilies({
        QStringLiteral("Segoe UI Variable"),
        QStringLiteral("Microsoft YaHei UI"),
        QStringLiteral("Segoe UI"),
    });
    font.setPointSizeF(pointSize);
    return font;
}

inline QFont Tokens::monoFont(qreal pointSize) {
    QFont font;
    font.setFamilies({
        QStringLiteral("Cascadia Mono"),
        QStringLiteral("Consolas"),
        QStringLiteral("Courier New"),
    });
    font.setPointSizeF(pointSize);
    font.setStyleHint(QFont::Monospace);
    return font;
}

}  // namespace sovereign::theme
