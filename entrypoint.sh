#!/bin/sh
# Runs Kontor as PUID:PGID. As root it would leave music files no one else
# can change. The music folders are never touched here, only /config.
set -e

if [ "$(id -u)" != "0" ]; then
	exec kontor-bin "$@"
fi

if [ "$1" = "serve" ]; then
	# A link in there goes to the new owner itself (-h), never what it points
	# to. The slash takes a /config that is a link as its folder; unset it
	# must not become "/".
	find "${KONTOR_CONFIG:?}/" \( ! -user "$PUID" -o ! -group "$PGID" \) -exec chown -h "$PUID:$PGID" {} +
fi

exec su-exec "$PUID:$PGID" kontor-bin "$@"
