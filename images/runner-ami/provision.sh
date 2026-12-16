#!/bin/bash
set -euxo pipefail

dnf install -y docker jq polkit amazon-cloudwatch-agent
systemctl enable docker

dnf clean all
rm -rf /var/cache/dnf

# AWS Marketplace rejects AMIs that carry SSH keys, host keys, or shell history.
# AL2023 regenerates host keys on first boot.
rm -f /home/ec2-user/.ssh/authorized_keys /root/.ssh/authorized_keys
rm -f /etc/ssh/ssh_host_*
rm -f /home/ec2-user/.bash_history /root/.bash_history
cloud-init clean --logs
