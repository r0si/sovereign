#include <QtTest/QtTest>

#include <QApplication>
#include <QImage>
#include <QLabel>
#include <QPainter>
#include <QPalette>
#include <QPixmap>
#include <QStandardItem>
#include <QStandardItemModel>
#include <QStyle>
#include <QStyleOptionViewItem>

#include "ui/theme/light_palette.h"
#include "ui/theme/pill_delegate.h"
#include "ui/theme/svg_icon_provider.h"
#include "ui/theme/theme_tokens.h"

class ThemeTest : public QObject {
    Q_OBJECT

private slots:
    void buildLightPaletteMatchesSpec() {
        const QPalette pal = sovereign::theme::buildLightPalette();
        QCOMPARE(pal.color(QPalette::Window), QColor(QStringLiteral("#F7F8FA")));
        QCOMPARE(pal.color(QPalette::Base), QColor(QStringLiteral("#FFFFFF")));
        QCOMPARE(pal.color(QPalette::WindowText), QColor(QStringLiteral("#111827")));
        QCOMPARE(pal.color(QPalette::Highlight), QColor(QStringLiteral("#2563EB")));
    }

    void svgIconsLoadAndRender() {
        const QStringList iconNames = {
            QStringLiteral("overview"),
            QStringLiteral("sessions"),
            QStringLiteral("infra"),
            QStringLiteral("ops"),
            QStringLiteral("events"),
            QStringLiteral("ai"),
            QStringLiteral("settings"),
            QStringLiteral("terminal"),
            QStringLiteral("folder"),
            QStringLiteral("screen"),
            QStringLiteral("topology"),
            QStringLiteral("search"),
            QStringLiteral("lock"),
            QStringLiteral("plus"),
            QStringLiteral("trash"),
            QStringLiteral("refresh"),
            QStringLiteral("panel-collapse"),
            QStringLiteral("panel-expand"),
            QStringLiteral("check"),
            QStringLiteral("chevron-down"),
            QStringLiteral("chevron-up"),
        };

        const QColor tint(QStringLiteral("#111827"));
        for (const QString& name : iconNames) {
            const QIcon icon = sovereign::theme::svgIcon(name, tint, 20);
            QVERIFY2(!icon.isNull(), qPrintable(QStringLiteral("Icon is null: ") + name));
            const QPixmap pm = icon.pixmap(20, 20);
            QVERIFY2(!pm.isNull(), qPrintable(QStringLiteral("Pixmap is null: ") + name));
            QCOMPARE(pm.deviceIndependentSize().toSize(), QSize(20, 20));
        }

        const QIcon missing = sovereign::theme::svgIcon(QStringLiteral("does-not-exist"), tint, 18);
        QVERIFY(missing.isNull());
    }

    void pillStylesMatchSpec() {
        using sovereign::theme::PillKind;
        using sovereign::theme::PillStyle;
        using sovereign::theme::pillStyle;

        const PillStyle online = pillStyle(PillKind::Online);
        QCOMPARE(online.bg, QColor(QStringLiteral("#ECFDF5")));
        QCOMPARE(online.fg, QColor(QStringLiteral("#047857")));

        const PillStyle offline = pillStyle(PillKind::Offline);
        QCOMPARE(offline.bg, QColor(QStringLiteral("#FEF2F2")));
        QCOMPARE(offline.fg, QColor(QStringLiteral("#B91C1C")));

        const PillStyle sleep = pillStyle(PillKind::Sleep);
        QCOMPARE(sleep.bg, QColor(QStringLiteral("#FFFBEB")));
        QCOMPARE(sleep.fg, QColor(QStringLiteral("#B45309")));

        const PillStyle elevated = pillStyle(PillKind::Elevated);
        QCOMPARE(elevated.bg, QColor(QStringLiteral("#EEF2FF")));
        QCOMPARE(elevated.fg, QColor(QStringLiteral("#4338CA")));

        const PillStyle neutral = pillStyle(PillKind::Neutral);
        QCOMPARE(neutral.bg, QColor(QStringLiteral("#F3F4F6")));
        QCOMPARE(neutral.fg, QColor(QStringLiteral("#374151")));
    }

    void applyLightThemeLoadsQssAndStyle() {
        auto* app = qobject_cast<QApplication*>(QCoreApplication::instance());
        QVERIFY(app != nullptr);

        sovereign::theme::applyLightTheme(*app);
        QVERIFY(app->style() != nullptr);
        const QString appliedQss = app->styleSheet();
        QVERIFY(!appliedQss.trimmed().isEmpty());
        QCOMPARE(app->palette().color(QPalette::Window), QColor(QStringLiteral("#F7F8FA")));
        QCOMPARE(app->palette().color(QPalette::Highlight), QColor(QStringLiteral("#2563EB")));

        // Verify the underlying base style behind QStyleSheetStyle is Fusion.
        app->setStyleSheet(QString());
        QCOMPARE(qApp->style()->objectName().compare(QStringLiteral("fusion"), Qt::CaseInsensitive), 0);
        sovereign::theme::applyLightTheme(*app);
        QCOMPARE(app->styleSheet(), appliedQss);
    }

    void pillDelegatePaintsNonTransparentPixels() {
        QStandardItemModel model(1, 1);
        auto* item = new QStandardItem(QStringLiteral("Online"));
        item->setData(QVariant::fromValue(sovereign::theme::PillKind::Online), Qt::UserRole + 1);
        model.setItem(0, 0, item);

        sovereign::theme::PillDelegate delegate;

        QImage canvas(140, 36, QImage::Format_ARGB32_Premultiplied);
        canvas.fill(Qt::transparent);

        QPainter painter(&canvas);
        QStyleOptionViewItem option;
        option.rect = QRect(0, 0, 140, 36);
        option.font = sovereign::theme::Tokens::uiFont();
        option.palette = sovereign::theme::buildLightPalette();

        delegate.paint(&painter, option, model.index(0, 0));
        painter.end();

        int nonTransparent = 0;
        for (int y = 0; y < canvas.height(); ++y) {
            for (int x = 0; x < canvas.width(); ++x) {
                if (qAlpha(canvas.pixel(x, y)) > 0) {
                    ++nonTransparent;
                }
            }
        }
        QVERIFY2(nonTransparent > 50, "Expected PillDelegate to paint visible pill pixels");
    }

    void disabledAndMutedLabelsRespectThemeColors() {
        auto* app = qobject_cast<QApplication*>(QCoreApplication::instance());
        QVERIFY(app != nullptr);
        sovereign::theme::applyLightTheme(*app);

        QLabel disabledLabel(QStringLiteral("Disabled"));
        disabledLabel.setEnabled(false);
        disabledLabel.ensurePolished();
        QCOMPARE(disabledLabel.palette().color(QPalette::Disabled, QPalette::WindowText),
                 sovereign::theme::Tokens::textMuted);

        QLabel secondaryLabel(QStringLiteral("Secondary"));
        secondaryLabel.setProperty("role", QStringLiteral("secondary"));
        secondaryLabel.ensurePolished();
        QCOMPARE(secondaryLabel.palette().color(QPalette::Active, QPalette::WindowText),
                 sovereign::theme::Tokens::textSecondary);
    }
};

QTEST_MAIN(ThemeTest)
#include "test_theme.moc"
