{
  inputs,
  system,
  ...
}:
let
  data = "/data/flash";
  port = "8765";
in
{
  systemd.tmpfiles.rules = [
    "d ${data} 0755 root root - -"
  ];

  virtualisation.oci-containers.containers = {
    flash = {
      image = "flash:latest";
      imageFile = inputs.flash.packages.${system}.docker;
      ports = [ "127.0.0.1:${port}:8765" ];
      volumes = [
        "${data}:/data"
      ];
      environment = {
        FLASH_SERVE_HOST  = "0.0.0.0";
        FLASH_SERVE_PORT  = "8765";
        FLASH_SERVE_TOKEN = "change-me";
        FLASH_SERVE_DATA  = "/data";
        FLASH_SERVE_WEB   = "true";
      };
    };
  };

  # The web UI has no authentication of its own: nginx protects everything but
  # the API (/decks and /activity), which checks its own token. A new API route
  # outside those two prefixes must be added here.
  # Create the file outside the repository, e.g. `htpasswd -B -c <file> <user>`.
  services.nginx.virtualHosts."flash.chambaz.xyz" = {
    enableACME = true;
    forceSSL = true;

    locations =
      let
        proxy = {
          proxyPass = "http://127.0.0.1:${port}";
          extraConfig = ''
            proxy_http_version 1.1;
            proxy_set_header Host              $host;
            proxy_set_header X-Real-IP         $remote_addr;
            proxy_set_header X-Forwarded-For   $proxy_add_x_forwarded_for;
            proxy_set_header X-Forwarded-Proto $scheme;
            proxy_set_header X-Forwarded-Host  $host;
          '';
        };
      in
      {
        "/" = proxy // {
          basicAuthFile = "/var/lib/secrets/flash-htpasswd";
        };
        "/decks" = proxy;
        "/activity" = proxy;
      };
  };
}
