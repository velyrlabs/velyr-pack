# BASE_IMAGE: the serversideup/php CLI base of one PHP version, from php-versions.txt (set by build.sh).
ARG BASE_IMAGE
FROM ${BASE_IMAGE}

ARG ALPINE_VERSION
ARG TARGETARCH
USER root
# The velyr-pack CLI turns velyr.toml into launch.toml at build time (built per arch by build.sh).
COPY velyr-pack-linux-${TARGETARCH} /usr/local/bin/velyr-pack
COPY extensions.txt /tmp/velyr/
RUN test -n "$ALPINE_VERSION" && test "$(. /etc/os-release && printf %s "$VERSION_ID")" = "$ALPINE_VERSION" \
    && docker-php-serversideup-set-id www-data 33:33 \
    && docker-php-serversideup-set-file-permissions --owner 33:33 --service cli \
    && install-php-extensions $(sed 's/#.*//' /tmp/velyr/extensions.txt) \
    && rm -rf /tmp/velyr

LABEL org.opencontainers.image.source="https://github.com/velyrlabs/velyr-pack" \
      io.buildpacks.base.distro.name="alpine" \
      io.buildpacks.base.distro.version="$ALPINE_VERSION" \
      io.buildpacks.stack.id="velyr.alpine"
ENV CNB_USER_ID=33 CNB_GROUP_ID=33
HEALTHCHECK NONE
USER 33:33
