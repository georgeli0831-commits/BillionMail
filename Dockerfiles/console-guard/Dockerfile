FROM alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf
LABEL org.okwhip.console-guard.policy="console-v1"
RUN apk add --no-cache nftables=1.1.6-r1 python3=3.14.10-r2
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1
COPY rules.py guard.py /guard/
WORKDIR /guard
ENTRYPOINT ["/usr/bin/python3", "/guard/guard.py"]
CMD ["run"]
HEALTHCHECK --interval=2s --timeout=3s --retries=2 CMD ["/usr/bin/python3", "/guard/guard.py", "health"]
