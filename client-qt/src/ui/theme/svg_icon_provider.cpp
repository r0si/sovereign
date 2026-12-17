#include "ui/theme/svg_icon_provider.h"

#include <QByteArray>
#include <QFile>
#include <QPainter>
#include <QPixmap>
#include <QSvgRenderer>

static void ensureIconResources() {
    Q_INIT_RESOURCE(resources);
}

namespace sovereign::theme {

QIcon svgIcon(const QString& name, const QColor& color, int sizePx) {
    ensureIconResources();

    if (name.isEmpty() || sizePx <= 0) {
        return {};
    }

    const QString resourcePath = name.endsWith(QStringLiteral(".svg"))
        ? QStringLiteral(":/icons/%1").arg(name)
        : QStringLiteral(":/icons/%1.svg").arg(name);

    QFile file(resourcePath);
    if (!file.open(QIODevice::ReadOnly)) {
        return {};
    }

    QByteArray svgBytes = file.readAll();
    if (svgBytes.isEmpty()) {
        return {};
    }

    // QtSvg does not resolve CSS `currentColor`; normalize to black before rendering and tinting.
    svgBytes.replace("currentColor", "#000000");

    QSvgRenderer renderer(svgBytes);
    if (!renderer.isValid()) {
        return {};
    }

    QIcon icon;
    for (const qreal dpr : {1.0, 2.0}) {
        const int pixelSize = qRound(sizePx * dpr);
        QPixmap pm(pixelSize, pixelSize);
        pm.setDevicePixelRatio(dpr);
        pm.fill(Qt::transparent);

        QPainter painter(&pm);
        painter.setRenderHint(QPainter::Antialiasing, true);
        renderer.render(&painter, QRectF(0.0, 0.0, sizePx, sizePx));

        if (color.isValid()) {
            painter.setCompositionMode(QPainter::CompositionMode_SourceIn);
            painter.fillRect(QRectF(0.0, 0.0, sizePx, sizePx), color);
        }
        painter.end();

        icon.addPixmap(pm);
    }

    return icon;
}

}  // namespace sovereign::theme
