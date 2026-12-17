#include <QtTest/QtTest>
#include <QCoreApplication>

class SmokeTest : public QObject {
    Q_OBJECT
private slots:
    void qtVersionIsAtLeast68() {
        QVERIFY(QT_VERSION >= QT_VERSION_CHECK(6, 8, 0));
    }
};

QTEST_MAIN(SmokeTest)
#include "test_smoke.moc"
