# The hub for a server: the web client, the bridges, and the programs that write
# voice messages as text. Build it from the root of the repository. The heavy
# steps run with a low priority, because the server has other work.

FROM node:26-trixie-slim@sha256:a74d637856659a6f5bb7e8e815a0c9c0be1901711ae0d0279c1e8a53e8d0c27e AS web
WORKDIR /src
RUN npm install --global pnpm@12.30.1
COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
COPY apps/client/package.json apps/client/
COPY e2e/package.json e2e/
RUN pnpm install --frozen-lockfile --filter @tutti/client...
COPY scripts/stamp-version.sh scripts/copy-pdf.sh scripts/
COPY apps/client apps/client
# There is no Git in the build, so the version comes from outside.
ARG TUTTI_NUMBER TUTTI_CODE TUTTI_DATE
RUN CI=1 nice -n 19 pnpm --filter @tutti/client build

FROM golang:1.27.5-trixie@sha256:9e90ede802d84ae4c908cea5ebd9751386bd5c925d94e51c45b38844341e4e50 AS hub
WORKDIR /src
ENV CGO_ENABLED=0
COPY go.mod go.sum ./
COPY bridges/go.mod bridges/go.sum bridges/
RUN go mod download && cd bridges && go mod download
COPY . .
RUN mkdir -p /out/bridges \
  && nice -n 19 go build -p 4 -trimpath -ldflags=-s -o /out/ ./cmd/hub ./cmd/tutti \
  && cd bridges && nice -n 19 go build -p 4 -trimpath -ldflags=-s -o /out/bridges/ ./whatsapp ./sms ./linkedin ./instagram ./signal

# GGML_NATIVE=OFF: the program then runs on each computer with AVX2, not only on
# the one that builds it.
FROM debian:trixie-slim@sha256:faa19aad47c2bab02ff384beff2e98af8a452d6a089015a639b502e123d48979 AS whisper
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates cmake curl g++ make
WORKDIR /src
RUN curl -fsSL -o whisper.tar.gz https://github.com/ggml-org/whisper.cpp/archive/refs/tags/v1.9.6.tar.gz \
  && echo "7ab15dc88022d2425ad94dcffd8abbf1b6d7018089b4e48d6b40780738e0b445  whisper.tar.gz" | sha256sum -c - \
  && tar -xzf whisper.tar.gz --strip-components=1 \
  && cmake -B build -DCMAKE_BUILD_TYPE=Release -DBUILD_SHARED_LIBS=OFF -DWHISPER_BUILD_TESTS=OFF \
    -DGGML_NATIVE=OFF -DGGML_OPENMP=OFF -DGGML_AVX=ON -DGGML_AVX2=ON -DGGML_FMA=ON -DGGML_F16C=ON -DGGML_BMI2=ON \
  && nice -n 19 cmake --build build --target whisper-cli -j 4

# Signal needs Java.
FROM eclipse-temurin:25-jre@sha256:daac5882d913911e9e6a8636545b89fa774963a97a2f18f57825d288246ff15a AS java
WORKDIR /src
COPY scripts/get-signal-cli.sh ./
RUN command -v curl > /dev/null || (apt-get update && apt-get install -y --no-install-recommends ca-certificates curl)
RUN ./get-signal-cli.sh /out/signal-cli

FROM debian:trixie-slim@sha256:faa19aad47c2bab02ff384beff2e98af8a452d6a089015a639b502e123d48979
RUN apt-get update \
  && apt-get install -y --no-install-recommends ca-certificates curl ffmpeg tzdata \
  && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY --from=whisper /src/build/bin/whisper-cli /usr/local/bin/
COPY --from=hub /out/tutti /usr/local/bin/
COPY --from=hub /out/hub ./
COPY --from=hub /out/bridges bridges
COPY --from=java /out/signal-cli bridges/signal-cli
COPY --from=java /opt/java/openjdk /opt/java
COPY --from=web /src/apps/client/dist web
COPY scripts/get-whisper.sh ./
USER 1000:1000
ENV PATH=/opt/java/bin:$PATH
ENV TUTTI_ADDR=0.0.0.0:7800 TUTTI_KEY_FILE=/data/secret.key TUTTI_WHISPER_MODEL=/data/whisper.bin
EXPOSE 7800
CMD ["./hub", "-web", "web", "-bridges", "bridges", "-android-app", "/android/Tutti.apk"]
