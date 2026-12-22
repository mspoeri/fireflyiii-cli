<?php

// Prints "token=<access token>" for a new personal access token of the user with the e-mail address in the
// first argument, named after the second argument. firefly.sh pipes this file into php in the container, whose
// working directory is the Firefly III installation.

declare(strict_types=1);

require 'vendor/autoload.php';
$app = require 'bootstrap/app.php';
$app->make(Illuminate\Contracts\Console\Kernel::class)->bootstrap();

$user = FireflyIII\User::where('email', $argv[1])->firstOrFail();
fwrite(STDOUT, 'token=' . $user->createToken($argv[2])->accessToken . PHP_EOL);
