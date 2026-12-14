# Copyright 2020 Google LLC
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
# http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

# Multi-stage build to create the binary
FROM golang:1.26.12-bookworm@sha256:3b99e9aac875be108f84977411858dff8155b1ee26f154a4c025139f7b3353ff AS builder
WORKDIR /go/src/dynamodb-adapter

# Download dependencies in their own layer so it is only rebuilt when go.mod or go.sum change.
COPY go.mod go.sum ./
RUN go mod download

COPY . .

# Static binary so it runs on the distroless static base.
ARG PROXY_RELEASE_VERSION
RUN CGO_ENABLED=0 go build -trimpath \
  -ldflags "-X github.com/cloudspannerecosystem/dynamodb-adapter/config.proxyReleaseVersion=${PROXY_RELEASE_VERSION}" \
  -o dynamodb-adapter

# Minimal runtime image: CA certificates and tzdata, no shell or package manager, non-root user.
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
WORKDIR /app
COPY --from=builder /go/src/dynamodb-adapter/dynamodb-adapter .
COPY config.yaml .
USER nonroot:nonroot
CMD ["./dynamodb-adapter"]
