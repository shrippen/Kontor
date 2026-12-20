#!/bin/sh
# Runs Kontor as PUID:PGID. As root it would leave music files no one else
# can change. The music folders are never touched here, only /config.
set -e

if [ "$(id -u)" != "0" ]; then
	exec kontor-bin "$@"
fi

if [ "$1" = "serve" ]; then
	find "$KONTOR_CONFIG" \( ! -user "$PUID" -o ! -group "$PGID" \) -exec chown "$PUID:$PGID" {} +
fi

exec su-exec "$PUID:$PGID" kontor-bin "$@"
