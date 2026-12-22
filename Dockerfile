FROM python:3.13-alpine

LABEL org.opencontainers.image.source="https://github.com/mutovkin/immich-stacker" \
      org.opencontainers.image.description="Stack the files that belong to one shot in Immich" \
      org.opencontainers.image.licenses="MIT"

# Standard library only: nothing to install.
COPY immich-stack.py /app/immich-stack.py

# --apply writes its undo journal under $HOME/.local/state/immich-stack; mount /state to keep it.
RUN adduser -D -u 1000 -h /state stacker
ENV HOME=/state PYTHONUNBUFFERED=1
USER stacker
VOLUME /state

ENTRYPOINT ["python3", "/app/immich-stack.py"]
CMD ["--help"]
