#!/bin/sh
set -e

TEMPORAL_ADDRESS="${TEMPORAL_ADDRESS:-temporal:7233}"
NAMESPACES="general actions installs install-crons orgs apps app-branches components releases runners runner-healthcheck-crons canary infra-tests onboardings vcs emitters"

echo "Waiting for Temporal server to be ready..."
until temporal operator cluster health --address "$TEMPORAL_ADDRESS" 2>/dev/null; do
  echo "Temporal not ready yet, retrying in 2s..."
  sleep 2
done

echo "Temporal is ready. Creating namespaces..."
for ns in $NAMESPACES; do
  temporal operator namespace create "$ns" --address "$TEMPORAL_ADDRESS" 2>/dev/null || \
    echo "Namespace $ns already exists, continuing..."
done

echo "All namespaces created."
