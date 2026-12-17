# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
#
# The room of the spoken call in the IMS lab: the same pinned Asterisk package as .github/workflows/asterisk-mixer-lab.yml.
FROM ubuntu:24.04@sha256:168a88cc61bdd95c8f871e3903d4e0a525e340c2b28a70dadd6d1503ecc7c391
RUN apt-get update \
    && apt-get install -y --no-install-recommends 'asterisk=1:20.6.0~dfsg+~cs6.13.40431414-2build5' \
    && rm -rf /var/lib/apt/lists/*
CMD ["asterisk", "-f", "-n", "-U", "asterisk", "-G", "asterisk"]
