#!/usr/bin/bash

_SHGEN_CURRENT_DIR_NAME="$(basename $(pwd))"

if [[ "$_SHGEN_CURRENT_DIR_NAME" != "sh-gen" ]]; then
  echo "Source from root of sh-gen repo i.e:"
  echo ". .dev/regen-all.sh"
else
  go build .
  . <(./sh-gen -i -g .dev/k)
  . <(./sh-gen -i .dev/cd-search.sh)
  . <(./sh-gen -i -g main.go)
fi