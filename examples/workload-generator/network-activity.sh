#!/bin/bash

# Network activity generator script
# This script generates various network activities to trigger Tetragon events

echo "Starting network activity generator..."

# Function to generate HTTP requests
generate_http_traffic() {
    echo "Generating HTTP traffic..."
    for i in {1..5}; do
        curl -s http://nginx-test.tetragon-mcp.svc.cluster.local > /dev/null 2>&1 || true
        sleep 2
    done
}

# Function to generate DNS queries
generate_dns_queries() {
    echo "Generating DNS queries..."
    for domain in google.com github.com kubernetes.io; do
        nslookup $domain > /dev/null 2>&1 || true
        sleep 1
    done
}

# Function to generate Redis connections
generate_redis_activity() {
    echo "Generating Redis activity..."
    redis-cli -h redis-test.tetragon-mcp.svc.cluster.local ping > /dev/null 2>&1 || true
    redis-cli -h redis-test.tetragon-mcp.svc.cluster.local set test_key "test_value" > /dev/null 2>&1 || true
    redis-cli -h redis-test.tetragon-mcp.svc.cluster.local get test_key > /dev/null 2>&1 || true
}

# Main execution
while true; do
    generate_http_traffic
    generate_dns_queries
    generate_redis_activity
    
    echo "Sleeping for 30 seconds before next cycle..."
    sleep 30
done