#!/bin/bash -eu

HTTP_HOST="$(snapctl get http.host)"
HTTP_PORT="$(snapctl get http.port)"
HTTP_CORS_ALLOWED_ORIGINS="$(snapctl get http.cors-allowed-origins)"
HTTP_AUTH="$(snapctl get http.auth)"
API_KEY_PATH="$SNAP_COMMON/api-key.txt"
INFERENCE_STORAGE_FILE="$SNAP_DATA/storage.json"
export HTTP_HOST HTTP_PORT HTTP_CORS_ALLOWED_ORIGINS HTTP_AUTH API_KEY_PATH INFERENCE_STORAGE_FILE

VERBOSE="$(snapctl get verbose)"
if [ "$VERBOSE" = "true" ]; then
    export LOG_LEVEL="debug"
else
    export LOG_LEVEL="info"
fi

exec "$@"
