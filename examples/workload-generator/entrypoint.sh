#!/bin/bash

# Main entrypoint script for workload generator
# This script coordinates the execution of different test activities

echo "Starting Tetragon test workload generator..."

# Run different activities in background
echo "Starting network activity generator..."
/scripts/network-activity.sh &
NETWORK_PID=$!

echo "Starting file system activity generator..."
/scripts/file-activity.sh &
FILE_PID=$!

# Function to cleanup background processes
cleanup() {
    echo "Shutting down workload generators..."
    kill $NETWORK_PID $FILE_PID 2>/dev/null || true
    exit 0
}

# Set up signal handlers
trap cleanup SIGTERM SIGINT

# Wait for background processes
wait