<?php

// Prints "operator <name>" for every search operator of the installation, aliases included: the keys of operators in
// config/search.php, which the search accepts in a query. firefly.sh operators pipes this file into php in the
// container, like routes.php.

declare(strict_types=1);

require 'vendor/autoload.php';
$app = require 'bootstrap/app.php';
$app->make(Illuminate\Contracts\Console\Kernel::class)->bootstrap();

foreach (array_keys(config('search.operators')) as $name) {
    fwrite(STDOUT, 'operator ' . $name . PHP_EOL);
}
