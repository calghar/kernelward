#!/bin/bash

# Main event generation script for Tetragon MCP testing
# This script generates various system activities to trigger Tetragon security events

echo "Starting Tetragon event generator..."

# Wait a bit for services to be ready
sleep 10

# Function to generate HTTP requests to nginx
generate_http_traffic() {
    echo "Generating HTTP traffic to nginx..."
    local nginx_host="${NGINX_HOST:-nginx-test}.tetragon-mcp.svc.cluster.local"
    
    for i in {1..3}; do
        curl -s "http://$nginx_host" > /dev/null 2>&1 || echo "Failed to reach nginx"
        sleep 2
    done
}

# Function to generate Redis connections
generate_redis_activity() {
    echo "Generating Redis activity..."
    local redis_host="${REDIS_HOST:-redis-test}.tetragon-mcp.svc.cluster.local"
    
    # Try to connect and perform basic operations
    redis-cli -h "$redis_host" ping 2>/dev/null || echo "Redis ping failed"
    redis-cli -h "$redis_host" set test_key "test_value_$(date +%s)" 2>/dev/null || echo "Redis set failed"
    redis-cli -h "$redis_host" get test_key 2>/dev/null || echo "Redis get failed"
    redis-cli -h "$redis_host" del test_key 2>/dev/null || echo "Redis del failed"
}

# Function to generate DNS queries
generate_dns_queries() {
    echo "Generating DNS queries..."
    for domain in google.com github.com kubernetes.io; do
        nslookup "$domain" > /dev/null 2>&1 || echo "DNS query for $domain failed"
        sleep 1
    done
}

# Function to generate file system activities
generate_file_operations() {
    echo "Generating file system activities..."
    
    # Create test directory
    mkdir -p /tmp/tetragon-test
    
    # Create, write, read files
    for i in {1..2}; do
        local file="/tmp/tetragon-test/test_file_$i.txt"
        echo "Test data $i generated at $(date)" > "$file"
        cat "$file" > /dev/null
        chmod 644 "$file"
        sleep 1
    done
    
    # Clean up
    rm -rf /tmp/tetragon-test
}

# Function to generate process activities  
generate_process_activity() {
    echo "Generating process activities..."
    
    # Execute various system commands
    ps aux > /dev/null 2>&1
    ls -la /tmp > /dev/null 2>&1
    whoami > /dev/null 2>&1
    id > /dev/null 2>&1
    uname -a > /dev/null 2>&1
    
    # Try to execute some network utilities
    which curl > /dev/null 2>&1
    which wget > /dev/null 2>&1
}

# Main execution loop
echo "Event generator ready. Starting activity cycles..."

while true; do
    echo "--- Starting new activity cycle at $(date) ---"
    
    generate_http_traffic
    sleep 5
    
    generate_redis_activity  
    sleep 5
    
    generate_dns_queries
    sleep 5
    
    generate_file_operations
    sleep 5
    
    generate_process_activity
    sleep 5
    
    echo "--- Cycle complete. Waiting 30 seconds before next cycle ---"
    sleep 30
done