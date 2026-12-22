<?php

// Prints "params <JSON>" for every route under api/v1 whose controller method exists, HEAD left out. The JSON object
// has the method, the path without /api and with the parameter names of the server, the action and the sorted keys that
// the action and its request classes read. firefly.sh params pipes this file into php in the container, like
// routes.php; no controller is instantiated.
//
// The keys come from the source text, not from a run: the names in calls that read the request, and the names of
// validation rules, of which only the part before the first dot counts (accounts.* is accounts). So keys of other
// arrays in that code are listed too, and a key read in another way is missing.

declare(strict_types=1);

require 'vendor/autoload.php';
$app = require 'bootstrap/app.php';
$app->make(Illuminate\Contracts\Console\Kernel::class)->bootstrap();

// methodSource returns the source of a method.
function methodSource(ReflectionMethod $method): string
{
    $lines = file($method->getFileName());
    $start = $method->getStartLine() - 1;

    return implode('', array_slice($lines, $start, $method->getEndLine() - $start));
}

// requestSource returns the source of a request class, its traits and its parents up to the framework, and for an
// aggregate request also of every request it is composed of. $seen holds the classes that were already read.
function requestSource(string $name, array &$seen): string
{
    if (in_array($name, $seen, true)) {
        return '';
    }
    $seen[] = $name;
    $text = '';
    $class = new ReflectionClass($name);
    for ($part = $class; $part && str_starts_with($part->getName(), 'FireflyIII'); $part = $part->getParentClass()) {
        $text .= file_get_contents($part->getFileName());
        foreach ($part->getTraits() as $trait) {
            $text .= file_get_contents($trait->getFileName());
        }
    }
    if ($class->hasMethod('getRequests')) {
        $requests = $class->getMethod('getRequests')->invoke($class->newInstanceWithoutConstructor());
        foreach ($requests as $request) {
            $text .= requestSource(is_array($request) ? $request[0] : $request, $seen);
        }
    }

    return $text;
}

// keys returns the sorted keys read in the source text.
function keys(string $text): array
{
    $name = "'([a-z][a-z0-9_]*(?:\\[\\])?)(?:\\.[^']*)?'";
    $readers = '->(?:get|query|input|has|boolean|string|integer|date|filled|exists|all)|convert[A-Za-z]*'
        . '|getCarbon[A-Za-z]*|dateFromValue|arrayFromValue|clearString[A-Za-z]*|getAccounts[A-Za-z]*';
    preg_match_all("/(?:{$readers})\\(\\s*{$name}|{$name}\\s*=>\\s*(?:'|\\[|\\\$this)/", $text, $found);
    $keys = array_unique(array_filter(array_merge($found[1], $found[2])));
    sort($keys, SORT_STRING);

    return $keys;
}

foreach (app('router')->getRoutes() as $route) {
    $uses = $route->getAction('uses');
    if (!str_starts_with($route->uri(), 'api/v1/') || !is_string($uses) || !str_contains($uses, '@')) {
        continue;
    }
    [$class, $name] = explode('@', $uses);
    if (!method_exists($class, $name)) {
        continue;
    }
    $method = new ReflectionMethod($class, $name);
    $text = methodSource($method);
    $seen = [];
    foreach ($method->getParameters() as $parameter) {
        $type = $parameter->getType();
        if ($type instanceof ReflectionNamedType && is_subclass_of($type->getName(), Illuminate\Http\Request::class)) {
            $text .= requestSource($type->getName(), $seen);
        }
    }
    foreach (array_diff($route->methods(), ['HEAD']) as $verb) {
        fwrite(STDOUT, 'params ' . json_encode([
            'method' => $verb,
            'path' => substr($route->uri(), strlen('api')),
            'action' => $uses,
            'keys' => keys($text),
        ], JSON_UNESCAPED_SLASHES | JSON_THROW_ON_ERROR) . PHP_EOL);
    }
}
