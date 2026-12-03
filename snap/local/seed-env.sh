#!/bin/bash -eu

HTTP_HOST="$(snapctl get http.host)"
HTTP_PORT="$(snapctl get http.port)"
HTTP_CORS_ALLOWED_ORIGINS="$(snapctl get http.cors-allowed-origins)"
export HTTP_HOST HTTP_PORT HTTP_CORS_ALLOWED_ORIGINS

VERBOSE="$(snapctl get verbose)"
if [ "$VERBOSE" = "true" ]; then
    export LOG_LEVEL="debug"
else
    export LOG_LEVEL="info"
fi

exec "$@"
