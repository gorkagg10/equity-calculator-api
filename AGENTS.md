# Proyecto

Aplicación de gestión de portafolios con backend en Go, PostgreSQL y
dashboards en Grafana. El módulo de carteras gestiona activos, posiciones
y transacciones.

## Arquitectura

- Sigue la separación existente entre dominio, casos de uso y persistencia, preferiblemente siguiendo el patrón Domain Driven Design.
- Reutiliza los repositorios, tipos monetarios y migraciones del proyecto.
- Busca primero cómo se implementa y prueba una operación similar.

## Reglas de negocio

- Identifica la moneda, el sentido del tipo de cambio y la fecha de valoración.
- Mantén la precisión durante el cálculo y aplica el redondeo según el
  contrato de salida.
- Cubre con pruebas las reglas que cambien una valoración o un saldo.

## Entorno y verificación

- Usa PostgreSQL local y datos ficticios para las pruebas.
- Ejecuta las pruebas específicas del cambio y la suite aplicable.
- Entrega el diff con los comandos ejecutados, sus resultados y las
  decisiones de negocio pendientes.