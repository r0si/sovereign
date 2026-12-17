#include <QApplication>
#include <QMainWindow>

#include "core/version.h"

int main(int argc, char* argv[]) {
    QApplication app(argc, argv);
    app.setApplicationName(QStringLiteral("Sovereign"));
    app.setApplicationVersion(sovereign::appVersion());

    QMainWindow window;
    window.setWindowTitle(QStringLiteral("Sovereign"));
    window.resize(1280, 800);
    window.show();

    return app.exec();
}
