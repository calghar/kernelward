#!/bin/bash

# File system activity generator script
# This script generates various file system activities to trigger Tetragon events

echo "Starting file system activity generator..."

# Function to generate file operations
generate_file_operations() {
    echo "Generating file operations..."
    
    # Create test directory
    mkdir -p /tmp/tetragon-test
    
    # Create, write, read, and delete files
    for i in {1..3}; do
        echo "Test data $i $(date)" > /tmp/tetragon-test/test_file_$i.txt
        cat /tmp/tetragon-test/test_file_$i.txt > /dev/null
        chmod 644 /tmp/tetragon-test/test_file_$i.txt
        sleep 1
    done
    
    # Clean up files
    rm -f /tmp/tetragon-test/test_file_*.txt
}

# Function to generate process activities
generate_process_activity() {
    echo "Generating process activities..."
    
    # Execute various commands to generate process events
    ps aux > /dev/null
    ls -la /tmp > /dev/null
    whoami > /dev/null
    id > /dev/null
    uname -a > /dev/null
}

# Main execution
while true; do
    generate_file_operations
    generate_process_activity
    
    echo "Sleeping for 45 seconds before next cycle..."
    sleep 45
done