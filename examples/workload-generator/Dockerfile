# Workload Generator for Tetragon MCP Testing
FROM alpine:3.20

# Install required packages for the test scripts
RUN apk add --no-cache \
    bash \
    bind-tools \
    busybox-extras \
    ca-certificates \
    curl \
    redis

# Create scripts directory
RUN mkdir -p /scripts

# Copy all test scripts
COPY *.sh /scripts/

# Make scripts executable
RUN chmod +x /scripts/*.sh

# Set working directory
WORKDIR /scripts

# Use bash as default shell
SHELL ["/bin/bash", "-c"]

# Run the main entry point script
ENTRYPOINT ["/scripts/entrypoint.sh"]