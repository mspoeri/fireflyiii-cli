<?php

// Prints "route <METHOD> /v1/<path>" for every route under api/v1 that the installation serves, HEAD left out, with
// the parameter names of the server. firefly.sh routes pipes this file into php in the container, whose working
// directory is the Firefly III installation; it reads Laravel's route collection directly because
// `php artisan route:list` fails on this image (a controller constructor throws). No controller is instantiated.

declare(strict_types=1);

require 'vendor/autoload.php';
$app = require 'bootstrap/app.php';
$app->make(Illuminate\Contracts\Console\Kernel::class)->bootstrap();

foreach (app('router')->getRoutes() as $route) {
    $uri = $route->uri();
    if (!str_starts_with($uri, 'api/v1/')) {
        continue;
    }
    foreach ($route->methods() as $method) {
        if ($method === 'HEAD') {
            continue;
        }
        fwrite(STDOUT, 'route ' . $method . ' ' . substr($uri, strlen('api')) . PHP_EOL);
    }
}
