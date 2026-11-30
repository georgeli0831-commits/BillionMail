# LOCAL_BASE is a nonce local alias of the separately verified immutable base.
# The build script verifies the resulting RootFS layer prefix against that base.
ARG LOCAL_BASE=billionmail-core@sha256:a7fbab40d5f2d0c7a83133314f7a6f221012eb01342e8cf95e709d1b14b7dd23
FROM ${LOCAL_BASE}
ARG SOURCE_REVISION
LABEL org.opencontainers.image.revision=${SOURCE_REVISION}
LABEL org.okwhip.local-ai.profile="local-ai-v1"
# Production refuses a core built before the trusted-proxy client-address fix.
LABEL org.okwhip.core.trusted-proxy="v1"
RUN rm -rf /opt/billionmail/core/public/dist
COPY billionmail /opt/billionmail/core/billionmail
COPY dist/ /opt/billionmail/core/public/dist/
