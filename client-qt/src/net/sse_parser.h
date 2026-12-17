#pragma once

#include <QByteArray>
#include <QList>
#include <QString>
#include <QStringDecoder>
#include <QStringList>

namespace sovereign::net {

struct SseEvent {
    QString event;
    QString data;
    QString id;

    bool operator==(const SseEvent& other) const = default;
};

class SseParser {
public:
    SseParser();

    QList<SseEvent> feed(const QByteArray& chunk);
    QList<SseEvent> finish();
    void reset();

private:
    void consumeCompleteLines(QList<SseEvent>& out, bool flushIncomplete);
    void processLine(const QString& line, QList<SseEvent>& out);
    void dispatchEvent(QList<SseEvent>& out);

    QStringDecoder m_decoder;
    QString m_lineBuffer;
    QString m_eventType;
    QStringList m_dataLines;
    QString m_lastEventId;
    bool m_hasFields = false;
    bool m_atStreamStart = true;
};

} // namespace sovereign::net
