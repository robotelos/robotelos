# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0
#
# The room of the spoken call in the IMS lab: the same pinned Asterisk package as .github/workflows/asterisk-mixer-lab.yml.
FROM ubuntu:24.04
RUN apt-get update \
    && apt-get install -y --no-install-recommends 'asterisk=1:20.6.0~dfsg+~cs6.13.40431414-2build5' \
    && rm -rf /var/lib/apt/lists/*
CMD ["asterisk", "-f", "-n", "-U", "asterisk", "-G", "asterisk"]
