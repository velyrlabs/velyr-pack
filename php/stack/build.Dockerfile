FROM serversideup/php:8.4.28-cli-alpine-v5.2.0@sha256:091a9b4b78a3cbd4f2f5bc84d9e92d1f0b9eb7be21ca95da96c2df5e0f735772

ARG ALPINE_VERSION
USER root
COPY extensions.txt /tmp/velyr/
RUN test -n "$ALPINE_VERSION" && test "$(. /etc/os-release && printf %s "$VERSION_ID")" = "$ALPINE_VERSION" \
    && docker-php-serversideup-set-id www-data 33:33 \
    && docker-php-serversideup-set-file-permissions --owner 33:33 --service cli \
    && install-php-extensions $(sed 's/#.*//' /tmp/velyr/extensions.txt) \
    && rm -rf /tmp/velyr

LABEL io.buildpacks.base.distro.name="alpine" \
      io.buildpacks.base.distro.version="$ALPINE_VERSION" \
      io.buildpacks.stack.id="velyr.alpine"
ENV CNB_USER_ID=33 CNB_GROUP_ID=33
HEALTHCHECK NONE
USER 33:33
