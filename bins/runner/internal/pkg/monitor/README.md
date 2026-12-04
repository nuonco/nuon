# Monitor

This is a loop that takes stock of the VM resources and watches the runner systemctl for health.

## Image cleanup

The runner unit does not delete images when it stops. Doing so forced a full pull of the runner image on every restart
and removed the action image cache. Disk is reclaimed in two scoped places instead:

- `prune_runner_images.go` removes older versions of the runner image, hourly, and only once the configured image is
  present on the host.
- `launcher.ImageCache` collects action images that are idle or when the volume runs low.

The unit also only pulls the runner image when it is not already on the host, so a restart makes no registry calls. A
tag that is re-pushed with new content is therefore not picked up by a restart; runner updates change the tag.
