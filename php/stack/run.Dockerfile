# BASE_IMAGE: the serversideup/php FrankenPHP base of one PHP version, from php-versions.txt (set by build.sh).
ARG BASE_IMAGE
FROM ${BASE_IMAGE}

ARG ALPINE_VERSION
# VARIANT selects packages/<VARIANT>.txt on top of packages/run.txt (e.g. media adds ffmpeg).
ARG VARIANT=slim
USER root
COPY extensions.txt /tmp/velyr/
COPY packages /tmp/velyr/packages
# bash (packages/run.txt): the CNB launcher runs non-direct commands and profile.d scripts through bash.
RUN test -n "$ALPINE_VERSION" && test "$(. /etc/os-release && printf %s "$VERSION_ID")" = "$ALPINE_VERSION" \
    && docker-php-serversideup-set-id www-data 33:33 \
    && docker-php-serversideup-set-file-permissions --owner 33:33 --service frankenphp \
    && install-php-extensions $(sed 's/#.*//' /tmp/velyr/extensions.txt) \
    && apk add --no-cache $(sed 's/#.*//' /tmp/velyr/packages/run.txt) \
    && if [ -f "/tmp/velyr/packages/$VARIANT.txt" ]; then apk add --no-cache $(sed 's/#.*//' "/tmp/velyr/packages/$VARIANT.txt"); fi \
    && rm -rf /tmp/velyr

LABEL org.opencontainers.image.source="https://github.com/velyrlabs/velyr-pack" \
      io.buildpacks.base.distro.name="alpine" \
      io.buildpacks.base.distro.version="$ALPINE_VERSION" \
      io.buildpacks.stack.id="velyr.alpine"
ENV CNB_USER_ID=33 CNB_GROUP_ID=33
HEALTHCHECK NONE
USER 33:33
