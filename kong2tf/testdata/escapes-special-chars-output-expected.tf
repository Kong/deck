variable "control_plane_id" {
  type    = string
  default = "YOUR_CONTROL_PLANE_ID"
}

resource "konnect_gateway_service" "my_service" {
  name = "my.service"
  host = "example.com"

  control_plane_id = var.control_plane_id
}

resource "konnect_gateway_route" "my_route" {
  name = "my.route"
  paths = ["~/orders/(?<id>\\d+)$"]

  service = {
    id = konnect_gateway_service.my_service.id
  }
  control_plane_id = var.control_plane_id
}

resource "konnect_gateway_plugin_request_transformer" "my_route_request_transformer" {
  config = {
    add = {
      headers = ["x-literal:\"$${foo}\" %%{bar} C:\\temp"]
    }
  }

  route = {
    id = konnect_gateway_route.my_route.id
  }
  control_plane_id = var.control_plane_id
}

resource "konnect_gateway_plugin_pre_function" "my_route_pre_function" {
  config = {
    access = [
<<EOF
local id = ngx.re.match(ngx.var.uri, "\\d+")
kong.log("$${id} %%{id}")
EOF
]
  }

  route = {
    id = konnect_gateway_route.my_route.id
  }
  control_plane_id = var.control_plane_id
}

resource "konnect_gateway_plugin_opentelemetry" "my_service_opentelemetry" {
  config = {
    resource_attributes = {
      "service.name" = "my-service"
    }
  }

  service = {
    id = konnect_gateway_service.my_service.id
  }
  control_plane_id = var.control_plane_id
}

resource "konnect_gateway_consumer" "alice_example_com" {
  username = "alice@example.com"

  control_plane_id = var.control_plane_id
}

resource "konnect_gateway_consumer_group_member" "gold_tier_alice_example_com" {
  consumer_id = konnect_gateway_consumer.alice_example_com.id
  consumer_group_id = konnect_gateway_consumer_group.gold_tier.id
  control_plane_id = var.control_plane_id
}

resource "konnect_gateway_acl" "alice_example_com_acl_internal" {
  group = "internal"

  consumer_id = konnect_gateway_consumer.alice_example_com.id
  control_plane_id = var.control_plane_id
}

resource "konnect_gateway_consumer_group" "gold_tier" {
  name = "gold.tier"

  control_plane_id = var.control_plane_id
}
