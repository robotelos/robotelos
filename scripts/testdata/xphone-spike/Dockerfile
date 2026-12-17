# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

# The private lab of the xphone-go spike (robotelos/robotelos#687). Test-only; never a product image.
# Asterisk is the same pinned Ubuntu package as in .github/workflows/asterisk-mixer-lab.yml.
FROM ubuntu:24.04@sha256:168a88cc61bdd95c8f871e3903d4e0a525e340c2b28a70dadd6d1503ecc7c391 AS base
ENV DEBIAN_FRONTEND=noninteractive

FROM base AS asterisk
RUN apt-get update \
 && apt-get install -y --no-install-recommends 'asterisk=1:20.6.0~dfsg+~cs6.13.40431414-2build5' tcpdump \
 && rm -rf /var/lib/apt/lists/*
COPY asterisk/pjsip.conf asterisk/extensions.conf asterisk/logger.conf /etc/asterisk/
CMD ["asterisk", "-f", "-U", "root", "-G", "root"]

# The phones run as a static binary in this image; tcpdump records the wire beside them, SIPp registers an IMS line.
FROM base AS runner
RUN apt-get update \
 && apt-get install -y --no-install-recommends tcpdump 'sip-tester=1:3.7.2-1build3' \
 && rm -rf /var/lib/apt/lists/*
