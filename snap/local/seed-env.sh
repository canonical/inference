#!/bin/bash -eu

HTTP_HOST="$(snapctl get http.host)"
HTTP_PORT="$(snapctl get http.port)"
HTTP_CORS_ALLOWED_ORIGINS="$(snapctl get http.cors-allowed-origins)"
HTTP_AUTH="$(snapctl get http.auth)"
API_TOKEN_FILE="$SNAP_COMMON/api-token"
export HTTP_HOST HTTP_PORT HTTP_CORS_ALLOWED_ORIGINS HTTP_AUTH API_TOKEN_FILE

VERBOSE="$(snapctl get verbose)"
if [ "$VERBOSE" = "true" ]; then
    export LOG_LEVEL="debug"
else
    export LOG_LEVEL="info"
fi

exec "$@"
