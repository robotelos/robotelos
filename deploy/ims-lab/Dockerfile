# SPDX-FileCopyrightText: 2020-2025 Supreeth Herle
# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: BSD-2-Clause

# BSD 2-Clause License

# Copyright (c) 2020-2025, Supreeth Herle
# All rights reserved.

# Redistribution and use in source and binary forms, with or without
# modification, are permitted provided that the following conditions are met:

# 1. Redistributions of source code must retain the above copyright notice, this
#    list of conditions and the following disclaimer.

# 2. Redistributions in binary form must reproduce the above copyright notice,
#    this list of conditions and the following disclaimer in the documentation
#    and/or other materials provided with the distribution.

# THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS "AS IS"
# AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED TO, THE
# IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR PURPOSE ARE
# DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT HOLDER OR CONTRIBUTORS BE LIABLE
# FOR ANY DIRECT, INDIRECT, INCIDENTAL, SPECIAL, EXEMPLARY, OR CONSEQUENTIAL
# DAMAGES (INCLUDING, BUT NOT LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR
# SERVICES; LOSS OF USE, DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER
# CAUSED AND ON ANY THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY,
# OR TORT (INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
# OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.

# Derived from docker_open5gs at da68435950ae1a761e5d812aace5b6281b855da2.
# BuildKit named context 'upstream' is pinned in compose.yaml; 'repo' is this repository. Runtime never fetches or patches source.

# The commit of the core. The checkout and the result file of a proof both take it from here.
ARG KAMAILIO_COMMIT=9874599e41fa69cc3807676a7995a135a350a9ba

FROM ubuntu:jammy@sha256:b000e69a50ff940390233025e7a337fb8469b509e2334fa4d018ac30f3e18cdb AS dns

ENV DEBIAN_FRONTEND=noninteractive

# Install updates and dependencies
RUN apt-get update && \
	apt-get -y install tcpdump ntp ntpdate iproute2 net-tools \
					iputils-ping bind9 dnsutils

COPY --from=upstream /dns/ /mnt/dns/
CMD ["/mnt/dns/dns_init.sh"]

FROM ubuntu:jammy@sha256:b000e69a50ff940390233025e7a337fb8469b509e2334fa4d018ac30f3e18cdb AS mysql

ENV DEBIAN_FRONTEND=noninteractive

# Install updates and dependencies
RUN apt-get update && \
    apt-get -y install mysql-server ca-certificates

COPY --from=upstream /mysql/mysql_init.sh /mysql_init.sh
RUN chmod 755 /mysql_init.sh

RUN /etc/init.d/mysql stop

CMD ["/mysql_init.sh"]

FROM ubuntu:jammy@sha256:b000e69a50ff940390233025e7a337fb8469b509e2334fa4d018ac30f3e18cdb AS kamailio

ENV DEBIAN_FRONTEND=noninteractive

# Install updates and dependencies
RUN apt-get update && \
	apt-get -y install mysql-server tcpdump screen tmux ntp ntpdate git-core dkms \
					gcc flex bison libmysqlclient-dev make libssl-dev libcurl4-openssl-dev \
					libxml2-dev libpcre2-dev bash-completion g++ autoconf libmnl-dev \
					libsctp-dev libradcli-dev libradcli4 libjson-c-dev pkg-config iproute2 net-tools \
					iputils-ping libgcrypt20-dev libjansson-dev libevent-dev libnghttp2-dev uuid-dev

# Fetch Kamailio code
ARG KAMAILIO_COMMIT
RUN mkdir -p /usr/local/src/ && cd /usr/local/src/ && \
	git clone https://github.com/kamailio/kamailio && \
	cd kamailio && git checkout --detach "$KAMAILIO_COMMIT" && test "$(git rev-parse HEAD)" = "$KAMAILIO_COMMIT"

# Build and Install Kamailio
RUN cd /usr/local/src/kamailio && make cfg
COPY --from=upstream /ims_base/modules.lst /usr/local/src/kamailio/src/modules.lst
RUN cd /usr/local/src/kamailio && \
	make -j`nproc` Q=0 all | tee make_all.txt && \
	make install | tee make_install.txt && \
	ldconfig

COPY --from=upstream /ims_base/kamailio_init.sh /
COPY --from=upstream /icscf/ /mnt/icscf/
COPY --from=upstream /scscf/ /mnt/scscf/
COPY --from=upstream /pcscf/ /mnt/pcscf/
RUN apt-get update && apt-get install -y --no-install-recommends patch \
    && rm -rf /var/lib/apt/lists/*
COPY kamailio-lab.patch /tmp/kamailio-lab.patch
RUN patch --batch --forward --fuzz=0 -d /mnt -p1 < /tmp/kamailio-lab.patch \
    && rm /tmp/kamailio-lab.patch
COPY --chmod=755 check-cscf.sh /usr/local/bin/check-cscf
CMD ["/kamailio_init.sh"]

FROM ubuntu:jammy@sha256:b000e69a50ff940390233025e7a337fb8469b509e2334fa4d018ac30f3e18cdb AS pyhss

ENV DEBIAN_FRONTEND=noninteractive

# Install updates and dependencies
RUN apt-get update && \
    apt-get install -y --no-install-recommends \
        python3-pip \
        python3-dev \
        python3-setuptools \
        python3-wheel \
        git \
        pkg-config \
        libsystemd-dev \
        libmysqlclient-dev \
        libsctp-dev \
        gcc \
        mysql-server \
        lsb-release \
        curl \
        gpg


# packages.redis.io refuses its key file since 2026-12-16. PyHSS needs BLMPOP, so Redis 7: Ubuntu 22.04 has 6. The program
# comes from the official image of Redis 7.2, the last version with the BSD license.
COPY --from=redis@sha256:8ee762cfc4d740ebe5f1371b108487a129cf5fd68b40156d183fc17f0ae512dc /usr/local/bin/redis-server /usr/local/bin/redis-cli /usr/local/bin/
RUN apt-get update && \
    apt-get install -y --no-install-recommends libssl3 && redis-server --version

# Get pyhss code and install
RUN git clone https://github.com/nickvsnetworking/pyhss && \
    cd pyhss && git checkout --detach 71a91f6d9e6b910a74750e266edb7642ca8f9971 && test "$(git rev-parse HEAD)" = "71a91f6d9e6b910a74750e266edb7642ca8f9971"
RUN cd pyhss && pip3 install -r requirements.txt

RUN mkdir -p /pyhss/log/

WORKDIR /pyhss

COPY --from=upstream /pyhss/ /mnt/pyhss/
# Each of the three programs creates the tables that are missing. The upstream script starts the second one after 5 s. On a
# slow machine two of them create the same table, and one ends. So the others wait until the first one answers.
RUN sed -i '/^python3 apiService.py &$/,/^sleep 5$/ s#^sleep 5$#api=$!; until curl -sf -o /dev/null http://127.0.0.1:8080/ims_subscriber/list; do kill -0 $api || exit 1; sleep 1; done#' /mnt/pyhss/pyhss_init.sh \
    && test "$(grep -c '^api=$!; until curl' /mnt/pyhss/pyhss_init.sh)" = 1
CMD ["/mnt/pyhss/pyhss_init.sh"]

# The product under test, from the working tree.
FROM golang:1.27.5@sha256:69a66737734b5ce5a8fd0d5f4a6f2cfa052d4c5771d9617947b0603680551deb AS ims-as
# A go.mod that needs a newer Go fails here instead of downloading one.
ENV GOTOOLCHAIN=local CGO_ENABLED=0
WORKDIR /src
COPY --from=repo go.mod go.sum ./
COPY --from=repo ims ims
COPY --from=repo internal/version internal/version
COPY --from=repo cmd/robotelos-ims-as cmd/robotelos-ims-as
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go build -mod=readonly -trimpath -o /out/robotelos-ims-as ./cmd/robotelos-ims-as
# The tests that place calls in this lab (ims-lab-test go), and the program that prepares the spoken call (ims-lab-test speech).
COPY --from=repo protocol/protocoltest/telephony protocol/protocoltest/telephony
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go test -mod=readonly -trimpath -c -tags imslab -o /out/ims-lab-calls ./ims/lab \
    && go build -mod=readonly -trimpath -tags imslab -o /out/ims-lab-prepare ./ims/lab/cmd/ims-lab-prepare

# The SIP phones, the product under test and the packet capture. It starts from the PyHSS image only to use the pinned
# Diameter codec; no PyHSS service runs here.
FROM pyhss AS runner
COPY --from=upstream /scscf/CxDataType_Rel7.xsd /opt/ims-lab/CxDataType_Rel7.xsd
RUN apt-get update && apt-get install -y --no-install-recommends python3-lxml \
    && rm -rf /var/lib/apt/lists/*
# Pinned upstream static Linux x86-64 SIPp binary; same as the previous runner.
RUN test "$(uname -m)" = x86_64 \
    && curl --fail --silent --show-error --location --retry 3 https://github.com/SIPp/sipp/releases/download/v3.8.0/sipp -o /usr/local/bin/sipp \
    && printf '%s  %s\n' e4093db1f461b36404e0355a2d72618fd7423419d1fe7e8d5299f0a728629a1d /usr/local/bin/sipp | sha256sum --check \
    && chmod 755 /usr/local/bin/sipp
# Only the layers from here on change with our code.
COPY --chmod=755 runner.sh /usr/local/bin/ims-lab-runner
COPY --chmod=755 run-tests.sh /usr/local/bin/ims-lab-test
COPY --from=ims-as /out/robotelos-ims-as /out/ims-lab-calls /out/ims-lab-prepare /usr/local/bin/
# What the result file says about the lab: the commit of the core, and one digest of this directory without its README.
ARG KAMAILIO_COMMIT
RUN --mount=type=bind,from=repo,source=deploy/ims-lab,target=/lab \
    cd /lab && test -f compose.yaml && test -f Dockerfile \
    && printf '%s\n' "$KAMAILIO_COMMIT" > /opt/ims-lab/core-commit \
    && find . -path ./results -prune -o -type f ! -name README.md -print0 | LC_ALL=C sort -z | xargs -0 sha256sum \
        | sha256sum | cut -d ' ' -f 1 > /opt/ims-lab/sources-sha256
CMD ["ims-lab-runner", "start"]

# The spoken call (compose.speech.yaml). Nothing above needs the stages from here on, so the lab without it does not build them.
FROM golang:1.27.5@sha256:69a66737734b5ce5a8fd0d5f4a6f2cfa052d4c5771d9617947b0603680551deb AS phone-caller-build
ENV GOTOOLCHAIN=local CGO_ENABLED=0
WORKDIR /src
COPY --from=repo go.mod go.sum ./
COPY --from=repo protocol protocol
COPY --from=repo voice voice
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go build -mod=readonly -trimpath -o /out/phone-caller ./voice/cmd/phone-caller

# Ubuntu 24.04 as on the runner of .github/workflows/asterisk-mixer-lab.yml, which pins the same package of Asterisk.
FROM ubuntu:24.04@sha256:168a88cc61bdd95c8f871e3903d4e0a525e340c2b28a70dadd6d1503ecc7c391 AS speech-base
# The health checks ask over HTTP.
RUN apt-get update && apt-get install -y --no-install-recommends curl \
    && rm -rf /var/lib/apt/lists/*

FROM speech-base AS asterisk
# The version of .github/workflows/asterisk-mixer-lab.yml.
RUN apt-get update \
    && apt-get install -y --no-install-recommends 'asterisk=1:20.6.0~dfsg+~cs6.13.40431414-2build5' \
    && rm -rf /var/lib/apt/lists/*
COPY --chmod=755 asterisk.sh /usr/local/bin/ims-lab-asterisk
CMD ["ims-lab-asterisk", "start"]

FROM speech-base AS phone-caller
COPY --from=phone-caller-build /out/phone-caller /usr/local/bin/phone-caller
CMD ["phone-caller"]
