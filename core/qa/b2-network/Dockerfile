FROM alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf
RUN apk add --no-cache python3=3.14.10-r2
COPY sink.py probe.py entrypoint.py /qa/
RUN mkdir -p /opt/billionmail/core && printf '#!/bin/sh\nprintf "FIXTURE_BINARY_EXECUTED\\n"\n' >/opt/billionmail/core/billionmail && chmod 755 /opt/billionmail/core/billionmail
HEALTHCHECK NONE
ENTRYPOINT ["/usr/bin/python3", "/qa/probe.py"]
CMD ["serve"]
