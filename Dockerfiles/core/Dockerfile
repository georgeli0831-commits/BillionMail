FROM alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf

LABEL maintainer="https://github.com/aaPanel/BillionMail"

# Set environment variables
ENV LANG=C.UTF-8
ENV LC_ALL=C.UTF-8


# Platform-specific binary copy
ARG TARGETARCH
COPY core/billionmail-${TARGETARCH} /opt/billionmail/core/billionmail
COPY core/manifest /opt/billionmail/core/manifest
COPY core/languages /opt/billionmail/core/languages
COPY core/public /opt/billionmail/core/public
COPY core/resource /opt/billionmail/core/resource
COPY core/template /opt/billionmail/core/template

# Copy file
# COPY repositories /etc/apk/repositories
COPY stop-supervisor.sh /stop-supervisor.sh
COPY core.sh /core.sh
COPY restart_fail2ban.sh /restart_fail2ban.sh

# Pin requested packages; an unavailable version must fail the build.
# postgresql18-client is the tested provider of the original postgresql-client.
RUN apk add --no-cache \
    bash=5.3.9-r1 \
    ca-certificates=20261020-r0 \
    curl=8.23.0-r0 \
    supervisor=4.3.0-r1 \
    rsyslog=8.2610.0-r1 \
    tzdata=2026f-r0 \
    busybox-extras=1.37.0-r31 \
    postgresql18-client=18.7-r0 \
    fail2ban=1.1.0-r3 \
    iptables=1.8.13-r0 \
    ipset=7.24-r0 \
    && find /usr/lib -path '*/site-packages/fail2ban/tests' -type d -prune -exec rm -rf '{}' + \
    && test -z "$(find /usr/lib -path '*/site-packages/fail2ban/tests' -print -quit)" \
    && rm -rf /var/cache/apk/* \
    && chmod +x /stop-supervisor.sh /core.sh /restart_fail2ban.sh /opt/billionmail/core/billionmail

# Copy file

COPY supervisord.conf /etc/supervisor/supervisord.conf
COPY fail2ban.conf /etc/fail2ban/fail2ban.conf


ENTRYPOINT ["/core.sh"]
CMD ["/usr/bin/supervisord", "-c", "/etc/supervisor/supervisord.conf"]
