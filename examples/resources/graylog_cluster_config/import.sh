# Cluster config entries are imported using their class name. The imported
# config holds every property; keep only the ones to manage.
terraform import graylog_cluster_config.sidecar org.graylog.plugins.sidecar.system.SidecarConfiguration
