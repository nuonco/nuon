#!/bin/bash
#
# Boots a runner VM from assets shipped in the runner image. The instance user
# data pulls the image, copies this script and /bin/runner out of it, and runs
# this script as root. Nothing here downloads software: the only network calls
# go to IMDS, the EC2 API, and the runner API.
#
# Inputs:
#   NUON_BOOT_SHUTDOWN_PID  pid of the user data's hard-deadline shutdown timer,
#                           cancelled once the mng service is healthy.
#   /opt/nuon/runner/bin/runner  the runner binary copied out of the image.
#   /opt/nuon/runner/env.extra   optional KEY=VALUE lines from the template.
#   /root/.docker/config.json    registry credential config used for the pull.

set -euo pipefail

RUNNER_HOME=/opt/nuon/runner
RUNNER_BIN="$RUNNER_HOME/bin/runner"
SHUTDOWN_PID="${NUON_BOOT_SHUTDOWN_PID:-}"

if [ ! -x "$RUNNER_BIN" ]; then
  echo "runner binary missing at $RUNNER_BIN" >&2
  exit 1
fi

# Like systemd's EnvironmentFile, the last assignment wins. fetch-token has no
# sts-vendor login yet, so those runners still start with iid.
boot_auth_method() {
  local method
  method=$(sed -n 's/^RUNNER_AUTH_METHOD=//p' "$1" | tail -n 1 | tr -d "\"'[:space:]")
  case "$method" in
    "" | sts-vendor) method=iid ;;
  esac
  printf '%s' "$method"
}

imds_once() {
  local token
  token=$(curl -fsS --max-time 5 -X PUT -H 'X-aws-ec2-metadata-token-ttl-seconds: 300' http://169.254.169.254/latest/api/token) || return 1
  curl -fsS --max-time 5 -H "X-aws-ec2-metadata-token: $token" "http://169.254.169.254/latest/meta-data/$1"
}

imds() {
  local attempt value
  for attempt in 1 2 3 4 5; do
    if value=$(imds_once "$1") && [ -n "$value" ]; then
      printf '%s' "$value"
      return 0
    fi
    if [ "$attempt" -lt 5 ]; then
      sleep $((attempt * 2))
    fi
  done
  echo "could not read $1 from instance metadata after 5 attempts" >&2
  return 1
}

INSTANCE_ID=$(imds instance-id)
AWS_REGION=$(imds placement/region)
HOST_IP=$(imds local-ipv4)

get_tag() {
  local value
  value=$(aws ec2 describe-tags --region "$AWS_REGION" \
    --filters "Name=resource-id,Values=$INSTANCE_ID" "Name=key,Values=$1" \
    --query 'Tags[0].Value' --output text)
  if [ -z "$value" ] || [ "$value" = "None" ]; then
    echo "instance $INSTANCE_ID is missing the $1 tag" >&2
    return 1
  fi
  printf '%s' "$value"
}

RUNNER_ID=$(get_tag nuon_runner_id)
RUNNER_API_URL=$(get_tag nuon_runner_api_url)

id runner >/dev/null 2>&1 || useradd runner -G docker -d "$RUNNER_HOME"
usermod -a -G docker,root runner
echo "runner ALL= NOPASSWD: $(command -v shutdown) -h now" > /etc/sudoers.d/runner
chmod 0440 /etc/sudoers.d/runner
mkdir -p "$RUNNER_HOME/bin" /opt/nuon/runner-data /tmp/nuon-runner /var/log/nuon-runner-mng
install -d -o runner -g runner -m 0700 /opt/nuon/action-workspaces

# AL2023 backs /tmp with RAM, so keep runner workspaces on the root EBS volume.
mountpoint -q /tmp/nuon-runner || mount --bind /opt/nuon/runner-data /tmp/nuon-runner

cat > /etc/polkit-1/rules.d/50-runner-manage-nuon-service.rules << 'RULES'
polkit.addRule(function(action, subject) {
    if (action.id == "org.freedesktop.systemd1.reload-daemon" && subject.isInGroup("runner")) {
        return polkit.Result.YES;
    }
});
polkit.addRule(function(action, subject) {
    if (action.id == "org.freedesktop.systemd1.manage-units" && action.lookup("unit") == "nuon-runner.service" && subject.isInGroup("runner")) {
        return polkit.Result.YES;
    }
});
RULES
cat > /etc/polkit-1/rules.d/10-runner-shutdown.rules << 'RULES'
polkit.addRule(function(action, subject) {
    if ((action.id.includes("org.freedesktop.login1.power") || action.id.includes("org.freedesktop.login1.reboot") || action.id.includes("org.freedesktop.login1.set-reboot-")) && subject.isInGroup("runner")) {
        return polkit.Result.YES;
    }
});
RULES
systemctl restart polkit.service

touch /etc/systemd/system/nuon-runner.service
chown runner:runner /etc/systemd/system/nuon-runner.service

if [ -f /root/.docker/config.json ]; then
  install -D -m 0600 /root/.docker/config.json "$RUNNER_HOME/.docker/config.json"
fi

cat > "$RUNNER_HOME/env" << EOF
RUNNER_ID=$RUNNER_ID
RUNNER_API_URL=$RUNNER_API_URL
RUNNER_AUTH_METHOD=iid
AWS_REGION=$AWS_REGION
HOST_IP=$HOST_IP
EOF
if [ -f "$RUNNER_HOME/env.extra" ]; then
  sed 's/^export //' "$RUNNER_HOME/env.extra" >> "$RUNNER_HOME/env"
fi
chown -R runner:runner "$RUNNER_HOME"

AUTH_METHOD=$(boot_auth_method "$RUNNER_HOME/env")
# The management service and install container log in again from this file.
printf '\nRUNNER_AUTH_METHOD=%s\n' "$AUTH_METHOD" >> "$RUNNER_HOME/env"
token_ok=0
for _ in $(seq 1 12); do
  if sudo -u runner env RUNNER_ID="$RUNNER_ID" RUNNER_API_URL="$RUNNER_API_URL" AWS_REGION="$AWS_REGION" RUNNER_AUTH_METHOD="$AUTH_METHOD" "$RUNNER_BIN" mng fetch-token; then
    token_ok=1
    break
  fi
  sleep 15
done

cat > /etc/systemd/system/nuon-runner-mng.service << UNIT
[Unit]
Description=Nuon Runner Mng Service
[Service]
TimeoutStartSec=0
StandardOutput=file:/var/log/nuon-runner-mng/logs.log
StandardError=file:/var/log/nuon-runner-mng/errors.log
User=runner
EnvironmentFile=$RUNNER_HOME/env
ExecStart=$RUNNER_BIN mng
Restart=always
RestartSec=3
[Install]
WantedBy=default.target
UNIT
systemctl daemon-reload

if [ "$token_ok" != 1 ]; then
  echo "runner could not fetch a token, leaving the shutdown deadline in place" >&2
  exit 1
fi
systemctl enable --now nuon-runner-mng

CW_AGENT=/opt/aws/amazon-cloudwatch-agent
# Hosts from runner templates older than the CloudWatch agent requirement boot without logs
# rather than failing here and being replaced in a loop.
if [ -x "$CW_AGENT/bin/amazon-cloudwatch-agent-ctl" ]; then
  cat > "$CW_AGENT/etc/amazon-cloudwatch-agent.json" << EOF
{
  "agent": {
    "region": "$AWS_REGION",
    "logfile": "$CW_AGENT/logs/amazon-cloudwatch-agent.log"
  },
  "logs": {
    "logs_collected": {
      "files": {
        "collect_list": [
          {
            "file_path": "/var/log/nuon-runner-mng/*.log",
            "log_group_name": "runner-$RUNNER_ID",
            "log_stream_name": "nuon-runner-mng-{date}",
            "timezone": "UTC"
          }
        ]
      }
    },
    "log_stream_name": "nuon-runner-mng",
    "force_flush_interval": 10
  }
}
EOF
  systemctl enable amazon-cloudwatch-agent
  systemctl restart amazon-cloudwatch-agent
else
  echo "CloudWatch agent not installed, runner mng logs stay on the host in /var/log/nuon-runner-mng" >&2
fi

# Restart=always makes a crash-looping service look active between crashes, so require
# three consecutive samples of a running service whose current run is at least a minute old.
consecutive=0
for attempt in $(seq 1 20); do
  state=$(systemctl show nuon-runner-mng --property=ActiveState --value)
  sub_state=$(systemctl show nuon-runner-mng --property=SubState --value)
  entered=$(systemctl show nuon-runner-mng --property=ActiveEnterTimestamp --value)
  uptime=0
  if [ -n "$entered" ]; then
    entered_epoch=$(date -d "$entered" +%s 2>/dev/null || echo 0)
    if [ "$entered_epoch" -gt 0 ]; then
      uptime=$(($(date +%s) - entered_epoch))
    fi
  fi
  if [ "$state" = active ] && [ "$sub_state" = running ] && [ "$uptime" -ge 60 ]; then
    consecutive=$((consecutive + 1))
    [ "$consecutive" -ge 3 ] && break
  else
    consecutive=0
  fi
  echo "nuon-runner-mng: state=$state/$sub_state uptime=${uptime}s stable=$consecutive/3 (attempt $attempt/20)"
  sleep 15
done

if [ "$consecutive" -lt 3 ]; then
  echo "nuon-runner-mng did not stabilize, leaving the shutdown deadline in place" >&2
  exit 1
fi
if [ -n "$SHUTDOWN_PID" ]; then
  kill "$SHUTDOWN_PID" || true
fi
