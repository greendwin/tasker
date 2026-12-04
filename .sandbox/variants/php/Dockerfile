# check=skip=InvalidDefaultArgInFrom
ARG BASE_IMAGE
FROM ${BASE_IMAGE}

# This variant pins Ubuntu 24.04 (noble) in ./ubuntu-version: Ubuntu 26.04
# ships only PHP 8.5, and the ondrej/php PPA has no builds for 26.04 yet. Its
# noble builds cannot be mixed with newer releases' libxml2/libzip.
ARG PHP_VERSION=8.4

USER root

RUN apt-get update && apt-get install -y --no-install-recommends gnupg \
    && rm -rf /var/lib/apt/lists/*

# PHP from ondrej/php PPA (noble). Fetch the signing key over HTTPS to avoid
# relying on dirmngr/keyserver inside the build sandbox.
RUN set -eux; \
    install -d -m 0755 /etc/apt/keyrings; \
    curl -fsSL "https://keyserver.ubuntu.com/pks/lookup?op=get&search=0x71DAEAAB4AD4CAB6" \
        | gpg --dearmor -o /etc/apt/keyrings/ondrej-php.gpg; \
    echo "deb [signed-by=/etc/apt/keyrings/ondrej-php.gpg] https://ppa.launchpadcontent.net/ondrej/php/ubuntu noble main" \
        > /etc/apt/sources.list.d/ondrej-php.list; \
    apt-get update; \
    apt-get install -y --no-install-recommends \
        php${PHP_VERSION}-cli \
        php${PHP_VERSION}-xml \
        php${PHP_VERSION}-mbstring \
        php${PHP_VERSION}-curl \
        php${PHP_VERSION}-zip \
        php${PHP_VERSION}-intl \
        php${PHP_VERSION}-sqlite3 \
        php${PHP_VERSION}-gd \
        unzip; \
    rm -rf /var/lib/apt/lists/*

RUN curl -fsSL https://getcomposer.org/installer | php -- \
        --install-dir=/usr/local/bin --filename=composer

USER ${USERNAME}

# Pre-create volume mount points so named-volume init inherits user ownership
# instead of being created as root by the Docker daemon.
RUN mkdir -p /work/vendor
