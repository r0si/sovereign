#pragma once

#include <QByteArray>
#include <QHash>
#include <QJsonValue>
#include <QObject>
#include <QSslCertificate>
#include <QString>
#include <QUrl>
#include <functional>

class QNetworkReply;

namespace sovereign::net {

enum class TlsTrustDecision {
    TrustedMatch,
    UnknownHost,
    FingerprintMismatch,
};

TlsTrustDecision verifyTlsFingerprint(const QString& host,
                                      const QString& actualSha256Hex,
                                      const QHash<QString, QString>& trustedFingerprints);

QString formatCertSha256(const QSslCertificate& cert);

using ApiCallback = std::function<void(const QByteArray& body, int httpStatus, const QString& error)>;

class TransportIface : public QObject {
    Q_OBJECT

public:
    explicit TransportIface(QObject* parent = nullptr) : QObject(parent) {}
    ~TransportIface() override = default;

    virtual void setBaseUrl(const QUrl& url) = 0;
    virtual QUrl baseUrl() const { return {}; }

    virtual void login(const QString& username, const QString& password, ApiCallback cb) = 0;
    virtual void get(const QString& path, ApiCallback cb) = 0;
    virtual void postJson(const QString& path, const QJsonValue& body, ApiCallback cb) = 0;
    virtual void putJson(const QString& path, const QJsonValue& body, ApiCallback cb) = 0;
    virtual void patchJson(const QString& path, const QJsonValue& body, ApiCallback cb) {
        Q_UNUSED(path);
        Q_UNUSED(body);
        Q_UNUSED(cb);
    }
    virtual void deleteReq(const QString& path, ApiCallback cb) = 0;
    virtual void postRaw(const QString& path,
                         const QByteArray& data,
                         const QString& contentType,
                         ApiCallback cb) = 0;

    virtual QNetworkReply* getStream(const QString& path) {
        Q_UNUSED(path);
        return nullptr;
    }

    virtual QNetworkReply* postSseStream(const QString& path, const QJsonValue& body) {
        Q_UNUSED(path);
        Q_UNUSED(body);
        return nullptr;
    }

signals:
    void sessionExpired();
    void tlsCertificateMismatch(const QString& host, const QString& expectedFp, const QString& actualFp);
    void tlsUntrustedCertificate(const QString& host, const QString& actualFp);
};

} // namespace sovereign::net
