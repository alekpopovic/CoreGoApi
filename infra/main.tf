terraform {
  required_providers {
    helm = {
      source  = "hashicorp/helm"
      version = "~> 2.17.0"
    }
  }
}
variable "environment" {
  type = string
  validation {
    condition     = contains(["staging", "production"], var.environment)
    error_message = "Select staging or production."
  }
}
variable "image" { type = string }
variable "kubeconfig" { type = string }
variable "context" { type = string }
provider "helm" {
  kubernetes {
    config_path    = var.kubeconfig
    config_context = var.context
  }
}
resource "helm_release" "corego" {
  name      = "corego"
  namespace = "corego-${var.environment}"
  chart     = "${path.module}/../chart"
  atomic    = true
  wait      = true
  timeout   = 600
  values    = [yamlencode({ image = var.image, environment = var.environment })]
}
