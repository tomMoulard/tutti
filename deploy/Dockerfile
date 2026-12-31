# The image of the server. GoReleaser (.goreleaser.yaml) builds the programs and
# the page first, and gives them to this file.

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
ARG TARGETPLATFORM
COPY $TARGETPLATFORM/tutti /usr/local/bin/
COPY $TARGETPLATFORM/hub ./
COPY $TARGETPLATFORM/whatsapp $TARGETPLATFORM/sms $TARGETPLATFORM/linkedin $TARGETPLATFORM/instagram $TARGETPLATFORM/messenger $TARGETPLATFORM/gvoice $TARGETPLATFORM/x $TARGETPLATFORM/googlechat $TARGETPLATFORM/signal bridges/
COPY --from=java /out/signal-cli bridges/signal-cli
COPY --from=java /opt/java/openjdk /opt/java
COPY apps/client/dist web
COPY scripts/get-whisper.sh ./
# A new volume takes the owner of this folder.
RUN mkdir /data && chown 1000:1000 /data
USER 1000:1000
ENV PATH=/opt/java/bin:$PATH
ENV TUTTI_ADDR=0.0.0.0:7800 TUTTI_KEY_FILE=/data/secret.key TUTTI_WHISPER_MODEL=/data/whisper.bin
EXPOSE 7800
CMD ["./hub", "-web", "web", "-bridges", "bridges", "-android-app", "/android/Tutti.apk"]
